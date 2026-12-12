package machine

import "testing"

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{{"14", "14.0", 0}, {"26.2", "14", 1}, {"12.4", "12.10", -1}, {"13", "12.8", 1}}
	for _, c := range cases {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("CompareVersions(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseCUDAVersion(t *testing.T) {
	h := "| NVIDIA-SMI 560.35.03   Driver Version: 560.35.03   CUDA Version: 12.6     |"
	if got := parseCUDAVersion(h); got != "12.6" {
		t.Errorf("got %q", got)
	}
}

func TestChooseOrder(t *testing.T) {
	m := &Info{OS: "linux", Arch: "x64", Backends: map[string]bool{"cpu": true, "vulkan": true, "cuda12": true}}
	got, err := m.Choose([]string{"linux-x64-cpu", "linux-x64-vulkan", "linux-x64-cuda12", "macos-arm64-metal"}, "")
	if err != nil || got != "linux-x64-cuda12" {
		t.Errorf("got %s, %v", got, err)
	}
	m.Backends["cuda12"] = false
	if got, _ := m.Choose([]string{"linux-x64-cpu", "linux-x64-cuda12", "linux-x64-vulkan"}, ""); got != "linux-x64-vulkan" {
		t.Errorf("without CUDA got %s", got)
	}
	if _, err := m.Choose([]string{"macos-arm64-metal"}, ""); err == nil {
		t.Error("a Mac-only kit fitted a Linux machine")
	}
	if _, err := m.Choose([]string{"macos-arm64-metal", "linux-x64-cpu"}, "macos-arm64-metal"); err == nil {
		t.Error("forcing another OS's platform accepted")
	}
	if got, _ := m.Choose([]string{"linux-x64-cpu", "linux-x64-futurebackend"}, ""); got != "linux-x64-cpu" {
		t.Errorf("unknown backend not ignored: %s", got)
	}
}

func TestCheckRequirement(t *testing.T) {
	m := &Info{Memory: 32 * GiB, OSName: "macOS 26.2", OSVersion: "26.2", Backends: map[string]bool{}}
	checks := m.CheckRequirement(32, 0, "14", "cuda >= 12.4")
	if len(checks) != 3 {
		t.Fatalf("%d checks", len(checks))
	}
	if !*checks[0].OK || !*checks[1].OK {
		t.Error("32 GB and macOS 26 should meet 32 GB and 14")
	}
	if *checks[2].OK {
		t.Error("no NVIDIA driver should fail a CUDA requirement")
	}
	if c := m.CheckRequirement(48, 0, "", ""); *c[0].OK {
		t.Error("32 GB met a 48 GB requirement")
	}
}

func TestDescription(t *testing.T) {
	m := &Info{CPU: "Apple M2 Pro", Memory: 32 * GiB}
	if got := m.Description(); got != "Apple M2 Pro, 32 GB" {
		t.Errorf("got %q", got)
	}
}

func TestDetectHere(t *testing.T) {
	m, err := Detect()
	if err != nil {
		t.Fatal(err)
	}
	if m.Memory <= 0 || m.CPU == "" || !m.Backends["cpu"] {
		t.Errorf("incomplete detection: %+v", m)
	}
}
