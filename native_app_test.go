package main

import (
	"bytes"
	"context"
	"image"
	"image/jpeg"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

// This test never dispatches input to the desktop.
func TestAppJPEG(t *testing.T) {
	if os.Getenv("MI9_APP_JPEG") != "1" {
		t.Skip("requires Android phone")
	}
	dev := device()
	if dev == "" {
		t.Fatal("need one phone")
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &session{d: display{W: 1560, H: 720}, ctx: ctx, cancel: cancel, path: "/" + key() + "/", input: make(chan gesture, 100), changed: make(chan struct{}), moved: make(chan struct{}), mode: make(chan bool, 1)}
	s.once.Do(func() {})
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 1560, 720)), nil)
	s.send(b.Bytes())
	s.allowed.Store(true)
	server := httptest.NewServer(s)
	defer server.Close()
	defer cancel()
	s.host = strings.TrimPrefix(server.URL, "http://")
	addr := "tcp:" + strings.Split(s.host, ":")[1]
	adb("-s", dev, "reverse", "--no-rebind", addr, addr)
	if !strings.Contains(adb("-s", dev, "reverse", "--list"), addr+" "+addr) {
		t.Fatal("reverse")
	}
	defer adb("-s", dev, "reverse", "--remove", addr)
	adb("-s", dev, "shell", "am", "start", "-n", "dev.fannis.mi9screen/.Connect", "--es", "session", server.URL+s.path)
	for i := 0; i < 100; i++ {
		time.Sleep(100 * time.Millisecond)
		s.Lock()
		ok := s.decoder == "Android JPEG"
		s.Unlock()
		if ok && len(s.input) > 0 {
			e := <-s.input
			t.Log(e.Op, e.X, e.Y)
			if e.Op == "tap" {
				return
			}
		}
	}
	t.Fatal("expected a tap after JPEG decode")
}
