// Package machine reads the computer omk runs on and chooses which of a kit's platforms fits it.
package machine

import (
	"fmt"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// GiB is the unit of every *_gb field: machines are sold in binary gigabytes labelled "GB".
const GiB = 1 << 30

// GPU is a discrete graphics card.
type GPU struct {
	Vendor string `json:"vendor"`
	Name   string `json:"name"`
	VRAM   int64  `json:"vram_bytes"`
	// CUDA is the highest CUDA version the installed NVIDIA driver supports, e.g. "12.4".
	CUDA string `json:"cuda,omitempty"`
}

// Info describes the machine.
type Info struct {
	OS        string          `json:"os"`         // macos, linux, windows
	Arch      string          `json:"arch"`       // arm64, x64
	OSName    string          `json:"os_name"`    // e.g. "macOS 26.2"
	OSVersion string          `json:"os_version"` // e.g. "26.2"
	CPU       string          `json:"cpu"`
	Memory    int64           `json:"memory_bytes"`
	GPUs      []GPU           `json:"gpus,omitempty"`
	Backends  map[string]bool `json:"backends"`
}

// Detect reads the machine.
func Detect() (*Info, error) {
	info := &Info{OS: osName(), Arch: archName(), Backends: map[string]bool{"cpu": true}}
	if err := detect(info); err != nil {
		return nil, err
	}
	detectNVIDIA(info)
	return info, nil
}

func osName() string {
	switch runtime.GOOS {
	case "darwin":
		return "macos"
	default:
		return runtime.GOOS
	}
}

func archName() string {
	switch runtime.GOARCH {
	case "amd64":
		return "x64"
	default:
		return runtime.GOARCH
	}
}

// Prefix is the "<os>-<arch>-" every platform of this machine starts with.
func (m *Info) Prefix() string { return m.OS + "-" + m.Arch + "-" }

// Description is the machine as a tested_on line shows it: "Apple M2 Pro, 32 GB".
func (m *Info) Description() string {
	parts := []string{m.CPU, fmt.Sprintf("%d GB", roundGB(m.Memory))}
	for _, g := range m.GPUs {
		parts = append(parts, fmt.Sprintf("%s %d GB", g.Name, roundGB(g.VRAM)))
	}
	return strings.Join(parts, ", ")
}

// MaxVRAM returns the largest dedicated GPU memory, 0 without a discrete GPU.
func (m *Info) MaxVRAM() int64 {
	var max int64
	for _, g := range m.GPUs {
		if g.VRAM > max {
			max = g.VRAM
		}
	}
	return max
}

// CUDA returns the highest CUDA version the drivers support, "" without NVIDIA.
func (m *Info) CUDA() string {
	best := ""
	for _, g := range m.GPUs {
		if g.CUDA != "" && (best == "" || CompareVersions(g.CUDA, best) > 0) {
			best = g.CUDA
		}
	}
	return best
}

func roundGB(b int64) int64 { return (b + GiB/2) / GiB }

// BackendOrder is the preference among a kit's platforms: dedicated GPU backends first, CPU last.
var BackendOrder = []string{"cuda13", "cuda12", "rocm", "vulkan", "sycl", "metal", "mlx", "cpu"}

// Choose picks the best of the kit's platforms for this machine. forced, when set, is used as is if
// the kit has it and the machine supports it.
func (m *Info) Choose(platforms []string, forced string) (string, error) {
	if forced != "" {
		for _, p := range platforms {
			if p == forced {
				if !strings.HasPrefix(p, m.Prefix()) {
					return "", fmt.Errorf("platform %s is not for this machine (%s…)", p, m.Prefix())
				}
				return p, nil
			}
		}
		return "", fmt.Errorf("the kit has no platform %s (it has: %s)", forced, strings.Join(platforms, ", "))
	}

	rank := map[string]int{}
	for i, b := range BackendOrder {
		rank[b] = i
	}

	var fitting []string
	for _, p := range platforms {
		if !strings.HasPrefix(p, m.Prefix()) {
			continue
		}
		backend := strings.TrimPrefix(p, m.Prefix())
		if _, known := rank[backend]; known && m.Backends[backend] {
			fitting = append(fitting, p)
		}
	}
	if len(fitting) == 0 {
		return "", fmt.Errorf("this kit has no version for this machine yet (it is for %s; this machine is %s, with %s)",
			strings.Join(platforms, ", "), strings.TrimSuffix(m.Prefix(), "-"), strings.Join(m.BackendList(), ", "))
	}
	sort.SliceStable(fitting, func(i, j int) bool {
		return rank[strings.TrimPrefix(fitting[i], m.Prefix())] < rank[strings.TrimPrefix(fitting[j], m.Prefix())]
	})
	return fitting[0], nil
}

// BackendList returns the backends present, in preference order.
func (m *Info) BackendList() []string {
	var out []string
	for _, b := range BackendOrder {
		if m.Backends[b] {
			out = append(out, b)
		}
	}
	return out
}

// CompareVersions compares dotted numeric versions: -1, 0 or 1. Missing parts count as 0.
func CompareVersions(a, b string) int {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(strings.TrimSpace(pa[i]))
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(strings.TrimSpace(pb[i]))
		}
		if x != y {
			if x < y {
				return -1
			}
			return 1
		}
	}
	return 0
}

// detectNVIDIA asks nvidia-smi, present wherever the NVIDIA driver is installed.
func detectNVIDIA(info *Info) {
	path, err := exec.LookPath("nvidia-smi")
	if err != nil {
		return
	}
	out, err := exec.Command(path, "--query-gpu=name,memory.total", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return
	}
	cuda := ""
	if header, err := exec.Command(path).Output(); err == nil {
		cuda = parseCUDAVersion(string(header))
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Split(line, ",")
		if len(fields) < 2 {
			continue
		}
		mib, _ := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64)
		info.GPUs = append(info.GPUs, GPU{Vendor: "NVIDIA", Name: strings.TrimSpace(fields[0]), VRAM: mib << 20, CUDA: cuda})
	}
	if cuda != "" {
		if CompareVersions(cuda, "12") >= 0 {
			info.Backends["cuda12"] = true
		}
		if CompareVersions(cuda, "13") >= 0 {
			info.Backends["cuda13"] = true
		}
	}
}

func parseCUDAVersion(header string) string {
	const marker = "CUDA Version:"
	i := strings.Index(header, marker)
	if i < 0 {
		return ""
	}
	rest := strings.TrimSpace(header[i+len(marker):])
	if j := strings.IndexAny(rest, " |\n"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

// Check compares the machine with a requires entry: each line is met, not met, or not checkable.
type Check struct {
	What string `json:"what"`
	Need string `json:"need"`
	Have string `json:"have"`
	OK   *bool  `json:"ok"` // nil when it cannot be checked
}

// CheckRequirement evaluates memory_gb, vram_gb, os and driver.
func (m *Info) CheckRequirement(memGB, vramGB float64, osMin, driver string) []Check {
	var out []Check
	yes, no := true, false
	b := func(v bool) *bool {
		if v {
			return &yes
		}
		return &no
	}

	if memGB > 0 {
		out = append(out, Check{"memory", fmt.Sprintf("%g GB", memGB), fmt.Sprintf("%d GB", roundGB(m.Memory)),
			b(float64(m.Memory) >= memGB*GiB*0.98)})
	}
	if vramGB > 0 {
		out = append(out, Check{"GPU memory", fmt.Sprintf("%g GB", vramGB), fmt.Sprintf("%d GB", roundGB(m.MaxVRAM())),
			b(float64(m.MaxVRAM()) >= vramGB*GiB*0.98)})
	}
	if osMin != "" {
		c := Check{What: "operating system", Need: osMin + "+", Have: m.OSName}
		// On Linux the version of one distribution says nothing about another: not compared (spec §2.5).
		if m.OS != "linux" && isNumericVersion(osMin) && isNumericVersion(m.OSVersion) {
			c.OK = b(CompareVersions(m.OSVersion, osMin) >= 0)
		}
		out = append(out, c)
	}
	if driver != "" {
		c := Check{What: "driver", Need: driver}
		if name, min, ok := parseDriver(driver); ok && name == "cuda" {
			c.Have = "CUDA " + m.CUDA()
			if m.CUDA() == "" {
				c.Have = "no NVIDIA driver"
				c.OK = b(false)
			} else {
				c.OK = b(CompareVersions(m.CUDA(), min) >= 0)
			}
		}
		out = append(out, c)
	}
	return out
}

func isNumericVersion(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && r != '.' {
			return false
		}
	}
	return true
}

// parseDriver reads "cuda >= 12.4".
func parseDriver(s string) (name, min string, ok bool) {
	parts := strings.Fields(strings.ToLower(s))
	if len(parts) == 3 && parts[1] == ">=" {
		return parts[0], parts[2], true
	}
	return "", "", false
}
