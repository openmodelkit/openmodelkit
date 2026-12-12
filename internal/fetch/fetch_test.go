package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/openmodelkit/openmodelkit/internal/store"
)

func TestParseSource(t *testing.T) {
	s, dir, err := ParseSource("loomstar/Qwen4-Kit:2")
	if err != nil {
		t.Fatal(err)
	}
	if got := s.URL("model/a b.gguf"); got != "https://huggingface.co/loomstar/Qwen4-Kit/resolve/v2/model/a%20b.gguf" {
		t.Errorf("hf url: %s", got)
	}
	if dir != filepath.Join("huggingface.co", "loomstar", "qwen4-kit") {
		t.Errorf("store path: %s", dir)
	}
	o, _, _ := ParseSource("example.org/team/kit")
	if o.URL("omk.yaml") != "https://example.org/team/kit/latest/omk.yaml" {
		t.Errorf("other host: %s", o.URL("omk.yaml"))
	}
	if got := o.URL("model/a b#1.gguf"); got != "https://example.org/team/kit/latest/model/a%20b%231.gguf" {
		t.Errorf("other host, file name not encoded: %s", got)
	}
	h, _, _ := ParseSource("https://example.org/kits/x/omk.yaml")
	if h.URL("omk.yaml") != "https://example.org/kits/x/omk.yaml" {
		t.Errorf("http url: %s", h.URL("omk.yaml"))
	}
	if _, _, err := ParseSource("https://evil.example/a/../../../../x"); err == nil {
		t.Error("a URL with .. accepted")
	}
	if _, _, err := ParseSource("justaname"); err == nil {
		t.Error("a bare word that is no folder accepted")
	}
}

func TestElsewhereFindsOtherCaches(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HF_HUB_CACHE", "")
	t.Setenv("HF_HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")
	t.Setenv("OLLAMA_MODELS", "")
	body := "weights"
	sum := sha256.Sum256([]byte(body))
	sha := hex.EncodeToString(sum[:])

	hf := filepath.Join(home, ".cache", "huggingface", "hub", "models--org--repo", "blobs")
	os.MkdirAll(hf, 0o755)
	os.WriteFile(filepath.Join(hf, sha), []byte(body), 0o644)
	if got := Elsewhere(sha, int64(len(body))); got == "" {
		t.Fatal("Hugging Face cache not searched")
	}
	if Elsewhere(sha, 999) != "" {
		t.Error("a file of another size was taken")
	}

	s := &store.Store{Root: filepath.Join(home, "store")}
	if err := Adopt(s, Elsewhere(sha, int64(len(body))), sha, true, nil); err != nil {
		t.Fatal(err)
	}
	if !s.HasBlob(sha) {
		t.Error("not adopted")
	}
	if _, err := os.Stat(filepath.Join(hf, sha)); err != nil {
		t.Error("the other tool's file was moved or removed")
	}

	ol := filepath.Join(home, ".ollama", "models", "blobs")
	os.MkdirAll(ol, 0o755)
	other := strings.Repeat("b", 64)
	os.WriteFile(filepath.Join(ol, "sha256-"+other), []byte("x"), 0o644)
	if Elsewhere(other, 1) == "" {
		t.Error("Ollama blobs not searched")
	}
	if err := Adopt(s, filepath.Join(ol, "sha256-"+other), other, true, nil); err == nil {
		t.Error("a file whose content does not match its name was adopted")
	}
}

func TestToBlobResumesAndVerifies(t *testing.T) {
	body := strings.Repeat("0123456789", 1000)
	sum := sha256.Sum256([]byte(body))
	sha := hex.EncodeToString(sum[:])
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rg := r.Header.Get("Range"); rg != "" {
			from, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
			w.WriteHeader(http.StatusPartialContent)
			w.Write([]byte(body[from:]))
			return
		}
		w.Write([]byte(body))
	}))
	defer srv.Close()

	s := &store.Store{Root: t.TempDir()}
	// A partial download left by an interrupted run.
	os.MkdirAll(s.Root+"/blobs/sha256", 0o755)
	os.WriteFile(s.BlobPath(sha)+".part", []byte(body[:3000]), 0o644)

	if err := ToBlob(context.Background(), s, srv.URL, sha, int64(len(body)), nil); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(s.BlobPath(sha))
	if string(got) != body {
		t.Error("resumed file differs")
	}

	wrong := strings.Repeat("a", 64)
	if err := ToBlob(context.Background(), s, srv.URL, wrong, int64(len(body)), nil); err == nil {
		t.Error("hash mismatch accepted")
	}
	if s.HasBlob(wrong) {
		t.Error("a file with the wrong hash entered the store")
	}
}

func TestToBlobStopsAtDeclaredSize(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunk := bytes.Repeat([]byte("x"), 1<<16)
		for i := 0; i < 64; i++ { // 4 MB for a file declared as 10 bytes
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}))
	defer srv.Close()
	s := &store.Store{Root: t.TempDir()}
	err := ToBlob(context.Background(), s, srv.URL+"/f", strings.Repeat("a", 64), 10, nil)
	if err == nil || !strings.Contains(err.Error(), "more than") {
		t.Fatalf("got %v", err)
	}
	if _, err := os.Stat(s.BlobPath(strings.Repeat("a", 64)) + ".part"); err == nil {
		t.Error("the oversized part was kept")
	}
}

func TestToBlobTwoClientsAtOnce(t *testing.T) {
	body := bytes.Repeat([]byte("abcdefgh"), 1<<17) // 1 MiB, sent slowly
	sum := sha256.Sum256(body)
	sha := hex.EncodeToString(sum[:])
	var served int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&served, 1)
		for i := 0; i < len(body); i += 1 << 16 {
			w.Write(body[i : i+1<<16])
			w.(http.Flusher).Flush()
			time.Sleep(5 * time.Millisecond)
		}
	}))
	defer srv.Close()
	s := &store.Store{Root: t.TempDir()}
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { errs <- ToBlob(context.Background(), s, srv.URL, sha, int64(len(body)), nil) }()
	}
	for i := 0; i < 2; i++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
	if !s.HasBlob(sha) {
		t.Fatal("no blob")
	}
	if n := atomic.LoadInt32(&served); n != 1 {
		t.Errorf("the file was downloaded %d times; the second client should have waited", n)
	}
}

// A host that stops sending in the middle of a file, the way large downloads from busy hosts hang:
// the watchdog drops the connection and the download resumes from the .part on a new one. A busy
// answer (429 with Retry-After) is waited out, not counted as a failure.
func TestToBlobSurvivesStallsAndBusyAnswers(t *testing.T) {
	old, oldIdle := StallTimeout, MaxIdleAttempts
	StallTimeout, MaxIdleAttempts = 300*time.Millisecond, 3
	defer func() { StallTimeout, MaxIdleAttempts = old, oldIdle }()

	body := strings.Repeat("0123456789", 50000) // 500 KB
	sum := sha256.Sum256([]byte(body))
	sha := hex.EncodeToString(sum[:])
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		if n == 2 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		from := 0
		if rg := r.Header.Get("Range"); rg != "" {
			from, _ = strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
			w.WriteHeader(http.StatusPartialContent)
		}
		rest := body[from:]
		if n == 1 || n == 3 { // send a slice, then hang until the client gives up
			w.Write([]byte(rest[:100000]))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		w.Write([]byte(rest))
	}))
	defer srv.Close()

	s := &store.Store{Root: t.TempDir()}
	start := time.Now()
	if err := ToBlob(context.Background(), s, srv.URL, sha, int64(len(body)), nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(s.BlobPath(sha)); string(got) != body {
		t.Error("the file differs after resuming")
	}
	if requests.Load() != 4 {
		t.Errorf("%d requests, want 4 (stall, busy, stall, rest)", requests.Load())
	}
	if time.Since(start) > 20*time.Second {
		t.Error("too slow: the stalls were not cut")
	}
}

// A host that never sends anything gives up after MaxIdleAttempts, instead of hanging forever.
func TestToBlobGivesUpWhenNothingArrives(t *testing.T) {
	old, oldIdle := StallTimeout, MaxIdleAttempts
	StallTimeout, MaxIdleAttempts = 200*time.Millisecond, 2
	defer func() { StallTimeout, MaxIdleAttempts = old, oldIdle }()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	s := &store.Store{Root: t.TempDir()}
	err := ToBlob(context.Background(), s, srv.URL, strings.Repeat("b", 64), 1000, nil)
	if err == nil || !strings.Contains(err.Error(), "no data received") {
		t.Fatalf("got %v", err)
	}
}
