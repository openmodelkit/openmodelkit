package ref

import (
	"path/filepath"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in, full, short, store, base string
	}{
		{"loomstar/Qwen4-35B-A3B-UD-Q4_K_M", "huggingface.co/loomstar/Qwen4-35B-A3B-UD-Q4_K_M", "loomstar/Qwen4-35B-A3B-UD-Q4_K_M",
			"huggingface.co/loomstar/qwen4-35b-a3b-ud-q4_k_m", "https://huggingface.co/loomstar/Qwen4-35B-A3B-UD-Q4_K_M/resolve/main"},
		{"loomstar/kit:2", "huggingface.co/loomstar/kit:2", "loomstar/kit:2", "huggingface.co/loomstar/kit",
			"https://huggingface.co/loomstar/kit/resolve/v2"},
		{"example.org/team/kit", "example.org/team/kit", "example.org/team/kit", "example.org/team/kit",
			"https://example.org/team/kit/latest"},
		{"localhost:8080/team/kit:v3", "localhost:8080/team/kit:v3", "localhost:8080/team/kit:v3", "localhost_8080/team/kit",
			"http://localhost:8080/team/kit/v3"},
	}
	for _, c := range cases {
		r, err := Parse(c.in)
		if err != nil {
			t.Fatalf("%s: %v", c.in, err)
		}
		if r.String() != c.full || r.Short() != c.short || r.StorePath() != filepath.FromSlash(c.store) || r.BaseURL() != c.base {
			t.Errorf("%s:\n got %s | %s | %s | %s", c.in, r.String(), r.Short(), r.StorePath(), r.BaseURL())
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, s := range []string{"", "kit", "a/b/c", "org/../kit", "org/kit:", "/abs/path", "org/kit name"} {
		if _, err := Parse(s); err == nil {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestLooks(t *testing.T) {
	for s, want := range map[string]bool{
		"org/kit": true, "./kits/x": false, "/Users/me/kit": false, "https://example.org/k": false, "kit": false,
		"example.org/team/kit": true,
	} {
		if Looks(s) != want {
			t.Errorf("Looks(%q) = %v", s, !want)
		}
	}
}

func TestLoopbackIsExact(t *testing.T) {
	for host, want := range map[string]bool{"localhost": true, "localhost:8080": true, "127.0.0.1:9": true,
		"localhost.evil.com": false, "127.0.0.1.nip.io": false, "localhostx": false} {
		if isLoopback(host) != want {
			t.Errorf("%s: %v", host, !want)
		}
	}
}
