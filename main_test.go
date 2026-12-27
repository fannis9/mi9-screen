package main

import (
	"bytes"
	"context"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestAccess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &session{ctx: ctx, cancel: cancel, d: display{W: 1920, H: 1080}, lan: true, host: "192.168.1.2:3999", secret: key(), ticket: key(), path: "/" + key() + "/", mode: make(chan bool, 1)}
	get := func(host, path string, c *http.Cookie) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "http://"+host+path, nil)
		if c != nil {
			r.AddCookie(c)
		}
		s.ServeHTTP(w, r)
		return w
	}
	for _, p := range []string{s.path, s.path + "frame/0", s.path + "pointer", s.path + "stop", "/pair/wrong"} {
		if get(s.host, p, nil).Code != 404 {
			t.Fatal(p)
		}
	}
	if get("bad.host", "/pair/"+s.ticket, nil).Code != 404 {
		t.Fatal("host")
	}
	w := get(s.host, "/pair/"+s.ticket, nil)
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || get(s.host, "/pair/"+s.ticket, nil).Code != 410 {
		t.Fatal("replay")
	}
	if !strings.Contains(get(s.host, s.path, c).Body.String(), `data-width="1920" data-height="1080"`) {
		t.Fatal("sizing")
	}
	if get(s.host, s.path+"sharp", c).Code != 204 || !<-s.mode {
		t.Fatal("quality")
	}
	if get(s.host, s.path+"stop", c).Code != 204 || ctx.Err() == nil {
		t.Fatal("stop")
	}
}
func TestFrames(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	ds := displays()
	if len(ds) == 0 {
		t.Fatal("no monitor")
	}
	s := &session{ctx: ctx, cancel: cancel, d: ds[0], host: "127.0.0.1:45678", path: "/" + key() + "/", changed: make(chan struct{}), moved: make(chan struct{}), mode: make(chan bool, 1)}
	for _, sharp := range []bool{false, true} {
		if sharp {
			s.mode <- true
		}
		for {
			if ctx.Err() != nil {
				t.Fatal("frame timeout", message)
			}
			req := httptest.NewRequest("GET", "http://"+s.host+s.path+"frame/0", nil)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, req)
			if w.Code == 204 {
				continue
			}
			im, err := jpeg.DecodeConfig(bytes.NewReader(w.Body.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			t.Log(im.Width, im.Height)
			if sharp && im.Width == 1248 {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			break
		}
	}
	cancel()
	time.Sleep(time.Second)
}
