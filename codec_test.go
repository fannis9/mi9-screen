package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/jpeg"
	"io"
	"net/http/httptest"
	"os"
	"runtime"
	"testing"
	"time"
)

func TestHardwareFallback(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("MI9_HW_TEST") == "" {
		t.Skip("optional VA-API test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	s := &session{d: displays()[0], ctx: ctx, cancel: cancel, mode: make(chan bool, 1), changed: make(chan struct{}), moved: make(chan struct{}), path: "/" + key() + "/"}
	s.disable = make(chan struct{})
	s.prefer = true
	srv := httptest.NewServer(s)
	s.host = srv.Listener.Addr().String()
	defer func() { cancel(); srv.Close() }()
	get := func() {
		r, err := srv.Client().Get(srv.URL + s.path + "stream?avc=1")
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		for {
			var n uint32
			if e := binary.Read(r.Body, binary.BigEndian, &n); e != nil {
				t.Fatal(e)
			}
			d := make([]byte, n)
			if _, e := io.ReadFull(r.Body, d); e != nil {
				t.Fatal(e)
			}
			switch d[0] {
			case 'K':
				if !keyFrame(d[9:]) {
					t.Fatal("missing IDR")
				}
				t.Log("decodable GOP", len(d))
				return
			case 'D':
				t.Fatal("stream started on dependent frame")
			case 'J':
				t.Fatal("expected hardware encoder")
			}
		}
	}
	get()
	time.Sleep(600 * time.Millisecond)
	get()
	s.downgrade()
	for i := 0; i < 40; i++ {
		s.Lock()
		f := s.frame
		s.Unlock()
		if len(f) > 0 {
			if _, err := jpeg.DecodeConfig(bytes.NewReader(f)); err != nil {
				t.Fatal(err)
			}
			t.Log("JPEG restored")
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("no JPEG fallback")
}
