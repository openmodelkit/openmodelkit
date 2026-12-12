//go:build !windows

package proc

import (
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestStopKillsTheWholeTree(t *testing.T) {
	// A shell that starts a grandchild and ignores SIGTERM, like an engine that will not stop.
	cmd := exec.Command("sh", "-c", `trap "" TERM; sleep 60 & echo $!; wait`)
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	g, err := Start(cmd)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 32)
	n, _ := out.Read(buf)
	child, _ := strconv.Atoi(strings.TrimSpace(string(buf[:n])))
	if child == 0 {
		t.Fatal("no grandchild pid")
	}
	g.Stop(500 * time.Millisecond)
	select {
	case <-g.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("main process still running")
	}
	time.Sleep(200 * time.Millisecond)
	if err := syscall.Kill(child, 0); err == nil {
		t.Errorf("grandchild %d survived", child)
	}
	if ram, _ := g.Peak(); ram <= 0 {
		t.Error("no memory measured")
	}
}
