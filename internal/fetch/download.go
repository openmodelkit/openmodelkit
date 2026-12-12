// Package fetch downloads files into the store (resumable, verified) and pulls kits from a source.
package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/openmodelkit/openmodelkit/internal/store"
)

// UserAgent identifies omk to servers.
var UserAgent = "omk"

// Client is the HTTP client for every download; no overall timeout, since files are large.
var Client = &http.Client{Transport: &http.Transport{
	Proxy:                 http.ProxyFromEnvironment,
	ResponseHeaderTimeout: 60 * time.Second,
	IdleConnTimeout:       90 * time.Second,
}}

// ToBlob downloads url into the store as the blob sha256, resuming a partial download, and
// verifying the hash before the blob is kept. It does nothing when the blob is already there.
func ToBlob(ctx context.Context, s *store.Store, url, sha string, size int64, progress store.Progress) error {
	if s.HasBlob(sha) {
		return nil
	}
	unlock, err := s.Lock(sha)
	if err != nil {
		return err
	}
	defer unlock()
	if s.HasBlob(sha) { // another client finished it while we waited
		return nil
	}
	dst := s.BlobPath(sha)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	part := dst + ".part"

	// Large downloads from busy hosts break and stall: a connection stops sending, a host answers
	// 429. Each attempt resumes from the .part file. While attempts bring new bytes the download
	// goes on, however long it takes; it gives up only after MaxIdleAttempts in a row that brought
	// nothing.
	var lastErr error
	for idle := 0; ; {
		before := partSize(part)
		lastErr = downloadOnce(ctx, url, part, size, progress)
		if lastErr == nil {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(lastErr, errPermanent) {
			return lastErr
		}
		if partSize(part) > before {
			idle = 0
		} else {
			idle++
		}
		if idle >= MaxIdleAttempts {
			return lastErr
		}
		wait := time.Duration(1<<min(idle, 6)) * time.Second // 1 s … 64 s
		var later retryAfter
		if errors.As(lastErr, &later) && later.wait > wait {
			wait = later.wait
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}

	got, err := hashFile(part)
	if err != nil {
		return err
	}
	if got != sha {
		_ = os.Remove(part)
		return fmt.Errorf("%s: downloaded file has SHA-256 %s, the manifest says %s", url, got, sha)
	}
	return os.Rename(part, dst)
}

// StallTimeout is how long a download may go without receiving a byte before the connection is
// dropped and the download resumed on a new one. MaxIdleAttempts is how many attempts in a row may
// bring nothing before the download gives up.
var (
	StallTimeout    = 30 * time.Second
	MaxIdleAttempts = 8
)

// retryAfter is a busy answer (429, 503) with the wait the host asked for.
type retryAfter struct {
	status int
	wait   time.Duration
}

func (e retryAfter) Error() string { return fmt.Sprintf("HTTP %d, retry in %s", e.status, e.wait) }

var errStalled = errors.New("no data received for a while")

func partSize(path string) int64 {
	if st, err := os.Stat(path); err == nil {
		return st.Size()
	}
	return 0
}

var (
	errPermanent = errors.New("permanent error")
	errMismatch  = errors.New("the file does not match its SHA-256")
)

func writeFrom(r io.Reader, dst string) error {
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func downloadOnce(ctx context.Context, url, part string, size int64, progress store.Progress) error {
	var have int64
	if st, err := os.Stat(part); err == nil {
		have = st.Size()
	}
	if size > 0 && have == size {
		return nil
	}
	if have > size {
		_ = os.Remove(part)
		have = 0
	}

	// The watchdog drops a connection that stops sending: without it a stalled body read waits
	// forever. It is reset on every byte received.
	actx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stalled atomic.Bool
	watchdog := time.AfterFunc(StallTimeout, func() { stalled.Store(true); cancel() })
	defer watchdog.Stop()
	stallErr := func(err error) error {
		if stalled.Load() && ctx.Err() == nil {
			return fmt.Errorf("%s: %w", url, errStalled)
		}
		return err
	}

	req, err := http.NewRequestWithContext(actx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", UserAgent)
	if have > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(have, 10)+"-")
	}
	resp, err := Client.Do(req)
	if err != nil {
		return stallErr(err)
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		flags |= os.O_APPEND
	case http.StatusOK:
		flags |= os.O_TRUNC
		have = 0
	case http.StatusRequestedRangeNotSatisfiable:
		_ = os.Remove(part)
		return fmt.Errorf("%s: range not satisfiable, restarting", url)
	case http.StatusNotFound, http.StatusForbidden, http.StatusUnauthorized, http.StatusGone:
		return fmt.Errorf("%s: HTTP %d: %w", url, resp.StatusCode, errPermanent)
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		wait := 30 * time.Second
		if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && secs >= 0 {
			wait = min(time.Duration(secs)*time.Second, 10*time.Minute)
		}
		return fmt.Errorf("%s: %w", url, retryAfter{resp.StatusCode, wait})
	default:
		return fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}

	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	// discard removes the partial file; it is closed first, since Windows cannot remove an open file.
	discard := func() {
		_ = f.Close()
		_ = os.Remove(part)
	}

	total := size
	if total == 0 && resp.ContentLength > 0 {
		total = have + resp.ContentLength
	}
	// Never take more than the manifest declares: a server that keeps sending must not fill the disk.
	var body io.Reader = resp.Body
	{ // always: size is required, and 0 means an empty file
		body = io.LimitReader(resp.Body, size-have+1)
	}
	buf := make([]byte, 1<<20)
	done := have
	last := time.Now()
	for {
		if done > size {
			discard()
			return fmt.Errorf("%s: the server sent more than the %d bytes the manifest declares: %w", url, size, errPermanent)
		}
		n, rerr := body.Read(buf)
		if n > 0 {
			watchdog.Reset(StallTimeout)
			if _, err := f.Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			if progress != nil && time.Since(last) > 200*time.Millisecond {
				progress(done, total)
				last = time.Now()
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return stallErr(rerr)
		}
	}
	if progress != nil {
		progress(done, total)
	}
	if done > size {
		discard()
		return fmt.Errorf("%s: the server sent more than the %d bytes the manifest declares: %w", url, size, errPermanent)
	}
	if done != size {
		return fmt.Errorf("%s: got %d bytes, expected %d", url, done, size)
	}
	return nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// HashURL downloads url without keeping it and returns its SHA-256 (authenticity of small files).
// ErrNotFound means the server answered that it has no such file (404, 410): unlike a network
// failure, a finding about where the manifest says a file comes from.
var ErrNotFound = errors.New("not published there")

// HashURL downloads a URL and returns its SHA-256, reading at most limit bytes: a source that sends
// more than the manifest declares is refused before it costs anything.
func HashURL(ctx context.Context, url string, limit int64) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return "", fmt.Errorf("%s: HTTP %d: %w", url, resp.StatusCode, ErrNotFound)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return "", err
	}
	if n > limit {
		return "", fmt.Errorf("%s: the source sends more than the %d bytes the manifest declares", url, limit)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// FetchSmall downloads a small text resource (at most 64 KB). found is false on 404 or 410.
func FetchSmall(ctx context.Context, url string) (body []byte, found bool, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", UserAgent)
	resp, err := Client.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return nil, false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("%s: HTTP %d", url, resp.StatusCode)
	}
	body, err = io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	return body, true, err
}

// LinkOrCopy puts a blob at dst: a hard link when the filesystem allows, else a copy.
func LinkOrCopy(blob, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	_ = os.Remove(dst)
	if err := os.Link(blob, dst); err == nil {
		return nil
	}
	in, err := os.Open(blob)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
