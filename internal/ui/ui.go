// Package ui prints omk's output: plain text for people, JSON for apps.
package ui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"

	"github.com/openmodelkit/openmodelkit/internal/store"
)

// UI writes to stdout (results) and stderr (progress), as text or JSON lines.
type UI struct {
	Out     io.Writer
	Err     io.Writer
	JSON    bool
	Verbose bool // show every step; by default a person sees only what matters to them
	color   bool
	tty     bool
	mu      sync.Mutex
	pending bool // a progress line is on screen
}

// New builds the UI for this process.
func New(jsonOut bool) *UI {
	tty := term.IsTerminal(int(os.Stderr.Fd()))
	color := tty && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb"
	return &UI{Out: os.Stdout, Err: os.Stderr, JSON: jsonOut, color: color, tty: tty}
}

func (u *UI) paint(code, s string) string {
	if !u.color {
		return s
	}
	return "\033[" + code + "m" + s + "\033[0m"
}

// Bold, Green, Red, Yellow, Dim style text when colors are on.
func (u *UI) Bold(s string) string   { return u.paint("1", s) }
func (u *UI) Green(s string) string  { return u.paint("32", s) }
func (u *UI) Red(s string) string    { return u.paint("31", s) }
func (u *UI) Yellow(s string) string { return u.paint("33", s) }
func (u *UI) Dim(s string) string    { return u.paint("2", s) }

func (u *UI) clearProgress() {
	if u.pending {
		fmt.Fprint(u.Err, "\r\033[K")
		u.pending = false
	}
}

// Println prints a line of human output (to stdout). Silent in JSON mode.
func (u *UI) Println(format string, args ...any) {
	if u.JSON {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.clearProgress()
	fmt.Fprintf(u.Out, format+"\n", args...)
}

// Step prints a progress step (to stderr). In JSON mode it is an event line.
func (u *UI) Step(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if u.JSON {
		u.Event("step", map[string]any{"message": msg})
		return
	}
	if !u.Verbose {
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.clearProgress()
	fmt.Fprintln(u.Err, u.Dim("· "+msg))
}

// Warn prints a warning to stderr.
func (u *UI) Warn(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	if u.JSON {
		u.Event("warning", map[string]any{"message": msg})
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.clearProgress()
	fmt.Fprintln(u.Err, u.Yellow("! "+msg))
}

// Event writes one JSON line to stdout: {"event": name, ...fields}.
func (u *UI) Event(name string, fields map[string]any) {
	if !u.JSON {
		return
	}
	out := map[string]any{"event": name}
	for k, v := range fields {
		out[k] = v
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	b, _ := json.Marshal(out)
	fmt.Fprintln(u.Out, string(b))
}

// Result writes the command's result as the last event line: {"event": "result", "data": v}.
// In JSON mode stdout holds one JSON object per line and nothing else (docs/cli-json.md).
func (u *UI) Result(v any) {
	if !u.JSON {
		return
	}
	u.Event("result", map[string]any{"data": v})
}

// Error writes a failure as an event line: {"event": "error", "code": code, "message": msg}.
func (u *UI) Error(code, msg string) {
	u.Event("error", map[string]any{"code": code, "message": msg})
}

// Progress returns a progress callback: a line redrawn in a terminal, or, in JSON mode, a
// "progress" event at most every half second (and one at the end).
func (u *UI) Progress(label string) store.Progress {
	if u.JSON {
		var last time.Time
		return func(done, total int64) {
			if done != total && time.Since(last) < 500*time.Millisecond {
				return
			}
			last = time.Now()
			u.Event("progress", map[string]any{"item": label, "done": done, "total": total})
		}
	}
	if !u.tty {
		return nil
	}
	start := time.Now()
	return func(done, total int64) {
		u.mu.Lock()
		defer u.mu.Unlock()
		line := label + "  " + Bytes(done)
		if total > 0 {
			pct := float64(done) / float64(total) * 100
			line = fmt.Sprintf("%s  %5.1f%%  %s / %s", label, pct, Bytes(done), Bytes(total))
		}
		if secs := time.Since(start).Seconds(); secs > 1 {
			line += fmt.Sprintf("  %s/s", Bytes(int64(float64(done)/secs)))
		}
		fmt.Fprint(u.Err, "\r\033[K"+u.Dim(line))
		u.pending = true
	}
}

// Total returns progress callbacks for several files that draw one bar for all of them:
// "Downloading  ████████░░░░  1.6 / 2.4 GB · 1 min left". In JSON mode each file reports its own
// progress events, as Progress does.
func (u *UI) Total(label string, total int64) func(item string) store.Progress {
	if u.JSON {
		return func(item string) store.Progress { return u.Progress(item) }
	}
	if !u.tty {
		return func(string) store.Progress { return nil }
	}
	var (
		mu    sync.Mutex
		done  = map[string]int64{}
		start = time.Now()
	)
	return func(item string) store.Progress {
		return func(d, _ int64) {
			mu.Lock()
			done[item] = d
			var sum int64
			for _, v := range done {
				sum += v
			}
			mu.Unlock()
			u.mu.Lock()
			defer u.mu.Unlock()
			fmt.Fprint(u.Err, "\r\033[K"+bar(label, sum, total, time.Since(start)))
			u.pending = true
		}
	}
}

func bar(label string, done, total int64, elapsed time.Duration) string {
	const width = 24
	if total <= 0 {
		return label + "  " + Bytes(done)
	}
	if done > total {
		done = total
	}
	n := int(float64(width) * float64(done) / float64(total))
	line := fmt.Sprintf("%s  %s%s  %s / %s", label, strings.Repeat("█", n), strings.Repeat("░", width-n), Bytes(done), Bytes(total))
	if secs := elapsed.Seconds(); secs > 2 && done > 0 && done < total {
		left := time.Duration(float64(total-done) / (float64(done) / secs) * float64(time.Second))
		line += " · " + remaining(left)
	}
	return line
}

func remaining(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "less than a minute left"
	case d < 90*time.Minute:
		return fmt.Sprintf("%d min left", int(d.Minutes()+0.5))
	default:
		return fmt.Sprintf("%.1f h left", d.Hours())
	}
}

// Done clears a progress line.
func (u *UI) Done() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.clearProgress()
}

// StdinIsTerminal says whether a person can type answers.
func StdinIsTerminal() bool { return term.IsTerminal(int(os.Stdin.Fd())) }

// Ask reads one line from the terminal. ok is false when stdin is not a terminal.
func (u *UI) Ask(question string) (answer string, ok bool) {
	if u.JSON || !term.IsTerminal(int(os.Stdin.Fd())) { // apps answer with flags, never on stdin
		return "", false
	}
	u.mu.Lock()
	u.clearProgress()
	fmt.Fprint(u.Err, question)
	u.mu.Unlock()
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", true
	}
	return strings.TrimSpace(line), true
}

// Bytes formats a size in binary units, as "GB" like machines are labelled.
func Bytes(n int64) string {
	// Decimal units, as model hosts and file managers show file sizes: a file of 8,184,000,000
	// bytes is "8.2 GB" here and on its host. (Memory requirements stay in GiB, spec §2.5.)
	const unit = 1000
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "kMGTPE"[exp])
}

// Table prints aligned columns.
func (u *UI) Table(rows [][]string) {
	if u.JSON || len(rows) == 0 {
		return
	}
	widths := make([]int, len(rows[0]))
	for _, r := range rows {
		for i, c := range r {
			if l := visible(c); i < len(widths) && l > widths[i] {
				widths[i] = l
			}
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	u.clearProgress()
	for _, r := range rows {
		var b strings.Builder
		for i, c := range r {
			b.WriteString(c)
			if i < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[i]-visible(c)+2))
			}
		}
		fmt.Fprintln(u.Out, strings.TrimRight(b.String(), " "))
	}
}

// visible is the printed width of s, ignoring color codes.
func visible(s string) int {
	n, esc := 0, false
	for _, r := range s {
		switch {
		case r == '\033':
			esc = true
		case esc && r == 'm':
			esc = false
		case !esc:
			n++
		}
	}
	return n
}
