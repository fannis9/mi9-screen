package main

import (
	"context"
	"net"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestBoundPhone(t *testing.T) {
	for _, v := range []struct {
		data     string
		ok, gone bool
	}{
		{"", false, false},
		{"List of devices attached\n", false, true},
		{"List of devices attached\nmi999 device", false, true},
		{"List of devices attached\nmi99 unauthorized", false, false},
		{"List of devices attached\nmi99 offline", false, false},
		{"List of devices attached\nmi99 device", true, false},
	} {
		ok, gone := present(v.data, "mi99")
		if ok != v.ok || gone != v.gone {
			t.Fatalf("unexpected %v", v)
		}
	}
	m := new(monitorState)
	if m.plug(true) || m.plug(false) || m.plug(true) || !m.plug(true) {
		t.Fatal("disconnect debounce")
	}
	now := time.Now()
	m.fail(now)
	if m.next.Sub(now) != 2*time.Second {
		t.Fatal("retry delay")
	}
	if unlocked("showing=true interactiveState=INTERACTIVE_STATE_AWAKE") || unlocked("showing=false") || !unlocked("showing=false interactiveState=INTERACTIVE_STATE_AWAKE") {
		t.Fatal("lock gate")
	}
}
func TestAutoIP(t *testing.T) {
	a := []net.Addr{&net.IPNet{IP: net.ParseIP("192.168.1.3"), Mask: net.CIDRMask(24, 32)}}
	phone := net.ParseIP("192.168.1.7")
	if matchingIP(phone, a) != "192.168.1.3" || matchingIP(net.ParseIP("192.168.2.7"), a) != "" || matchingIP(net.ParseIP("127.0.0.1"), a) != "" {
		t.Fatal("subnet")
	}
	a = append(a, &net.IPNet{IP: net.ParseIP("192.168.1.4"), Mask: net.CIDRMask(24, 32)})
	if matchingIP(phone, a) != "" {
		t.Fatal("ambiguous")
	}
}
func TestAutoRuntime(t *testing.T) {
	if os.Getenv("MI9_RUNTIME_TEST") != "1" || runtime.GOOS != "linux" {
		t.Skip("requires unlocked desktop")
	}
	if !desktopReady(context.Background()) {
		t.Fatal("desktop locked")
	}
	if !unlocked(adb("-d", "shell", "dumpsys window policy | grep -E 'showing=|interactiveState='")) {
		t.Fatal("phone locked")
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := bindPhone(); err != nil || readBinding() != device() {
		t.Fatal("bind", err)
	}
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("MI9_NO_BROWSER", "1")
	close1, ok := instance("http://127.0.0.1:1234/mock/")
	if !ok {
		t.Fatal("first instance")
	}
	if _, ok := instance("http://127.0.0.1:1235/mock/"); ok {
		t.Fatal("duplicate")
	}
	close1()
	close2, ok := instance("http://127.0.0.1:1235/mock/")
	if !ok {
		t.Fatal("restart")
	}
	close2()
}
