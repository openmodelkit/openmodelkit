package proc

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// peakMemory sums VmHWM, the highest resident memory each process reached (/proc/<pid>/status).
func peakMemory(pids []int) int64 {
	var total int64
	for _, pid := range pids {
		f, err := os.Open(fmt.Sprintf("/proc/%d/status", pid))
		if err != nil {
			continue
		}
		s := bufio.NewScanner(f)
		for s.Scan() {
			fields := strings.Fields(s.Text())
			if len(fields) >= 2 && fields[0] == "VmHWM:" {
				kb, _ := strconv.ParseInt(fields[1], 10, 64)
				total += kb << 10
				break
			}
		}
		f.Close()
	}
	return total
}

// maxrssBytes converts ru_maxrss: kilobytes on Linux.
func maxrssBytes(v int64) int64 { return v << 10 }
