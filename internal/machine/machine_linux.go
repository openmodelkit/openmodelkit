package machine

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func detect(info *Info) error {
	info.CPU = cpuName()

	if f, err := os.Open("/proc/meminfo"); err == nil {
		s := bufio.NewScanner(f)
		for s.Scan() {
			fields := strings.Fields(s.Text())
			if len(fields) >= 2 && fields[0] == "MemTotal:" {
				kb, _ := strconv.ParseInt(fields[1], 10, 64)
				info.Memory = kb << 10
				break
			}
		}
		f.Close()
	}

	info.OSName, info.OSVersion = osRelease()

	if haveVulkan() {
		info.Backends["vulkan"] = true
	}
	if _, err := os.Stat("/opt/rocm"); err == nil {
		info.Backends["rocm"] = true
	}
	if _, err := os.Stat("/opt/intel/oneapi"); err == nil {
		info.Backends["sycl"] = true
	}
	return nil
}

func cpuName() string {
	f, err := os.Open("/proc/cpuinfo")
	if err != nil {
		return "unknown CPU"
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := s.Text()
		for _, key := range []string{"model name", "Model", "Hardware"} {
			if strings.HasPrefix(line, key) {
				if i := strings.Index(line, ":"); i >= 0 {
					return strings.TrimSpace(line[i+1:])
				}
			}
		}
	}
	return "unknown CPU"
}

func osRelease() (name, version string) {
	raw, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return "Linux", ""
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			values[k] = strings.Trim(v, `"`)
		}
	}
	name = values["PRETTY_NAME"]
	if name == "" {
		name = "Linux"
	}
	return name, values["VERSION_ID"]
}

func haveVulkan() bool {
	for _, dir := range []string{"/usr/lib", "/usr/lib64", "/usr/lib/x86_64-linux-gnu", "/usr/lib/aarch64-linux-gnu", "/usr/local/lib"} {
		if _, err := os.Stat(filepath.Join(dir, "libvulkan.so.1")); err == nil {
			return true
		}
	}
	return false
}
