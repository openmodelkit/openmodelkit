package proc

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// What a kit needs in RAM on Apple Silicon is not one number the kernel keeps, because engines use
// memory in two ways that macOS counts separately (measured 2026-12-12):
//
//   - llama.cpp maps the weights from their file. Those pages are in the resident set (RSS) but not
//     in the "physical footprint": a 1 GB model at 16K showed 1.4 GB resident, 0.3 GB footprint.
//   - MLX copies weights and cache into private GPU memory. That is in the footprint but not in the
//     resident set: Qwen3 0.6B after a 14K prompt showed 0.6 GB resident, 3.8 GB footprint.
//
// So each sample takes the larger of the two, and at the end the kernel's own peaks are added: the
// lifetime maximum footprint (rusage_info_v4) and, once the process exits, ru_maxrss.
// proc_pid_rusage is called through purego, so omk needs no cgo.

const rusageInfoV4 = 4

// rusage_info_v4 from <sys/resource.h>: a 16-byte UUID followed by 35 uint64 fields.
type rusageInfoV4Struct struct {
	UUID   [16]byte
	Fields [35]uint64
}

const (
	fieldResidentSize             = 6
	fieldPhysFootprint            = 7
	fieldLifetimeMaxPhysFootprint = 28
)

var (
	rusageOnce    sync.Once
	procPidRusage func(pid int32, flavor int32, buffer unsafe.Pointer) int32
)

func loadRusage() {
	lib, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	purego.RegisterLibFunc(&procPidRusage, lib, "proc_pid_rusage")
}

func rusage(pid int) (*rusageInfoV4Struct, bool) {
	rusageOnce.Do(loadRusage)
	if procPidRusage == nil {
		return nil, false
	}
	var info rusageInfoV4Struct
	if procPidRusage(int32(pid), rusageInfoV4, unsafe.Pointer(&info)) != 0 {
		return nil, false
	}
	return &info, true
}

// peakMemory sums, over the processes, the largest of resident size, footprint and lifetime peak
// footprint (sampled; the group keeps the maximum over time).
func peakMemory(pids []int) int64 {
	var total int64
	for _, pid := range pids {
		info, ok := rusage(pid)
		if !ok {
			continue
		}
		v := info.Fields[fieldResidentSize]
		for _, f := range []int{fieldPhysFootprint, fieldLifetimeMaxPhysFootprint} {
			if info.Fields[f] > v {
				v = info.Fields[f]
			}
		}
		total += int64(v)
	}
	return total
}

// maxrssBytes converts ru_maxrss: bytes on macOS.
func maxrssBytes(v int64) int64 { return v }
