package machine

import (
	"strings"

	"golang.org/x/sys/unix"
)

func detect(info *Info) error {
	cpu, err := unix.Sysctl("machdep.cpu.brand_string")
	if err != nil {
		return err
	}
	info.CPU = strings.TrimSpace(cpu)

	mem, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return err
	}
	info.Memory = int64(mem)

	if v, err := unix.Sysctl("kern.osproductversion"); err == nil {
		info.OSVersion = strings.TrimSpace(v)
		info.OSName = "macOS " + info.OSVersion
	}

	// Apple Silicon: Metal and MLX share the unified memory; Intel Macs run the CPU builds.
	if info.Arch == "arm64" {
		info.Backends["metal"] = true
		info.Backends["mlx"] = true
	}
	return nil
}
