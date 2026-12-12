package machine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var procGlobalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")

func detect(info *Info) error {
	info.CPU = "unknown CPU"
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE); err == nil {
		if v, _, err := k.GetStringValue("ProcessorNameString"); err == nil {
			info.CPU = strings.TrimSpace(v)
		}
		k.Close()
	}

	var ms memoryStatusEx
	ms.Length = uint32(unsafe.Sizeof(ms))
	if r, _, err := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&ms))); r == 0 {
		return fmt.Errorf("GlobalMemoryStatusEx: %w", err)
	}
	info.Memory = int64(ms.TotalPhys)

	v := windows.RtlGetVersion()
	// Windows 11 still reports itself as 10.0; its builds start at 22000. Kits write "11".
	major := v.MajorVersion
	if major == 10 && v.BuildNumber >= 22000 {
		major = 11
	}
	info.OSVersion = fmt.Sprintf("%d.%d.%d", major, v.MinorVersion, v.BuildNumber)
	name := "Windows 10"
	if v.MajorVersion == 10 && v.BuildNumber >= 22000 {
		name = "Windows 11"
	}
	info.OSName = fmt.Sprintf("%s (%s)", name, info.OSVersion)

	system := os.Getenv("SystemRoot")
	if system == "" {
		system = `C:\Windows`
	}
	if _, err := os.Stat(filepath.Join(system, "System32", "vulkan-1.dll")); err == nil {
		info.Backends["vulkan"] = true
	}
	if os.Getenv("HIP_PATH") != "" {
		info.Backends["rocm"] = true
	}
	if os.Getenv("ONEAPI_ROOT") != "" {
		info.Backends["sycl"] = true
	}
	return nil
}
