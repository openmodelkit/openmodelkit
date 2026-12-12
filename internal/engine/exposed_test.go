package engine

import (
	"net"
	"testing"
)

func TestExposedOn(t *testing.T) {
	local, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skip(err)
	}
	defer local.Close()
	if a := ExposedOn(local.Addr().(*net.TCPAddr).Port); a != "" {
		t.Errorf("a loopback listener reported as exposed on %s", a)
	}
	open, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Skip(err)
	}
	defer open.Close()
	go func() {
		for {
			c, err := open.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	if ExposedOn(open.Addr().(*net.TCPAddr).Port) == "" {
		addrs, _ := net.InterfaceAddrs()
		for _, a := range addrs {
			if ip, ok := a.(*net.IPNet); ok && !ip.IP.IsLoopback() && !ip.IP.IsLinkLocalUnicast() {
				t.Error("a listener on every interface was not seen")
				return
			}
		}
		t.Skip("no network interface besides loopback")
	}
}
