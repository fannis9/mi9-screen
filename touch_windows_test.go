package main

import (
	"os"
	"testing"
	"time"
	"unsafe"
)

func TestIsolatedCursor(t *testing.T) {
	if os.Getenv("MI9_TEST_XVFB") != "1" {
		t.Skip("runs only on isolated test desktop")
	}
	d := displays()[0]
	for _, e := range []gesture{{"", "tap", 300, 400, 0}, {"", "right", 475, 260, 0}, {"", "down", 300, 300, 0}, {"", "move", 400, 350, 0}, {"", "up", 420, 365, 0}, {"", "scroll", 500, 420, 1}} {
		if err := inject(d, e); err != nil {
			t.Fatal(err)
		}
		time.Sleep(50 * time.Millisecond)
		var p point
		u.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&p)))
		t.Log(e.Op, p)
		if int(p.x) != e.X || int(p.y) != e.Y {
			t.Error("cursor mismatch")
		}
	}
}
