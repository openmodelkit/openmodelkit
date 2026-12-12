//go:build !windows

package proc

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

type groupHandle struct{}

func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func (g *Group) attach() error { return nil }

// exitPeak is the kernel's record of the main process's peak resident set, once it has exited.
func (g *Group) exitPeak() int64 {
	if g.Cmd.ProcessState == nil {
		return 0
	}
	if ru, ok := g.Cmd.ProcessState.SysUsage().(*syscall.Rusage); ok {
		return maxrssBytes(int64(ru.Maxrss))
	}
	return 0
}

func (g *Group) terminate(grace time.Duration) {
	pgid := g.Cmd.Process.Pid
	_ = syscall.Kill(-pgid, syscall.SIGTERM)

	select {
	case <-g.done:
	case <-time.After(grace):
		_ = syscall.Kill(-pgid, syscall.SIGKILL)
		<-g.done
	}
	// Anything left in the group (a grandchild that ignored SIGTERM) goes too.
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
}

// childrenMap maps each process to its children, from ps (present on macOS and every Linux).
func childrenMap() map[int][]int {
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		return nil
	}
	m := map[int][]int{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		m[ppid] = append(m[ppid], pid)
	}
	return m
}
