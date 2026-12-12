// Package proc starts an engine as a group of processes, stops the whole group, and reads how much
// memory the group used at its peak.
package proc

import (
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Group is a started engine and everything it spawned.
type Group struct {
	Cmd   *exec.Cmd
	group groupHandle

	mu       sync.Mutex
	peakRAM  int64
	peakVRAM int64
	stop     chan struct{}
	stopped  sync.Once

	done    chan struct{} // closed when the main process has exited
	waitErr error
}

// Start starts cmd in its own process group (a Job Object on Windows), so that stopping it stops
// every process it created.
func Start(cmd *exec.Cmd) (*Group, error) {
	prepare(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	g := &Group{Cmd: cmd, stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		g.waitErr = cmd.Wait()
		close(g.done)
	}()
	if err := g.attach(); err != nil {
		_ = cmd.Process.Kill()
		<-g.done
		return nil, err
	}
	go g.sample()
	return g, nil
}

// Done is closed when the engine's main process has exited, for any reason.
func (g *Group) Done() <-chan struct{} { return g.done }

// Err is why the main process exited; valid after Done is closed.
func (g *Group) Err() error { return g.waitErr }

// sample polls memory while the engine runs; the peak the kernel recorded is added at exit.
func (g *Group) sample() {
	t := time.NewTicker(500 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-g.stop:
			return
		case <-t.C:
			g.Snapshot()
		}
	}
}

// Snapshot reads the group's memory now and keeps the highest values seen.
func (g *Group) Snapshot() {
	pids := g.pids()
	ram := peakMemory(pids)
	vram := nvidiaMemory(pids)
	g.mu.Lock()
	if ram > g.peakRAM {
		g.peakRAM = ram
	}
	if vram > g.peakVRAM {
		g.peakVRAM = vram
	}
	g.mu.Unlock()
}

// Peak returns the highest resident memory and dedicated GPU memory, in bytes. Call it after Stop
// to include the kernel's own record of the peak.
func (g *Group) Peak() (ram, vram int64) {
	select {
	case <-g.done:
		if p := g.exitPeak(); p > 0 {
			g.mu.Lock()
			if p > g.peakRAM {
				g.peakRAM = p
			}
			g.mu.Unlock()
		}
	default:
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.peakRAM, g.peakVRAM
}

// Stop stops the whole group: politely first, then by force after grace.
func (g *Group) Stop(grace time.Duration) {
	g.stopped.Do(func() {
		g.Snapshot()
		close(g.stop)
		g.terminate(grace)
	})
}

// pids returns the engine's process and all its descendants.
func (g *Group) pids() []int {
	root := g.Cmd.Process.Pid
	children := childrenMap()
	out := []int{root}
	for i := 0; i < len(out); i++ {
		out = append(out, children[out[i]]...)
	}
	return out
}

var (
	nvidiaOnce sync.Once
	nvidiaPath string
)

// nvidiaMemory sums the GPU memory nvidia-smi reports for the given processes.
func nvidiaMemory(pids []int) int64 {
	nvidiaOnce.Do(func() { nvidiaPath, _ = exec.LookPath("nvidia-smi") })
	if nvidiaPath == "" {
		return 0
	}
	out, err := exec.Command(nvidiaPath, "--query-compute-apps=pid,used_memory", "--format=csv,noheader,nounits").Output()
	if err != nil {
		return 0
	}
	want := map[int]bool{}
	for _, p := range pids {
		want[p] = true
	}
	var total int64
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Split(line, ",")
		if len(fields) < 2 {
			continue
		}
		pid, _ := strconv.Atoi(strings.TrimSpace(fields[0]))
		mib, _ := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64)
		if want[pid] {
			total += mib << 20
		}
	}
	return total
}
