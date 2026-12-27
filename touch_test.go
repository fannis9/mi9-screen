package main

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTouchGate(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &session{d: display{W: 1560, H: 720}, ctx: ctx, host: "127.0.0.1:5757", path: "/test/", input: make(chan gesture, 4)}
	s.last.Store(time.Now().Unix())
	submit := func(origin, body string) int {
		req := httptest.NewRequest("POST", "http://"+s.host+s.path+"touch", strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("X-Mi9", "touch")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w.Code
	}
	origin := "http://" + s.host
	down := `{"Op":"down","X":45,"Y":56}`
	if submit(origin, down) != 403 {
		t.Fatal("input default")
	}
	s.allowed.Store(true)
	if submit("http://other", down) != 403 || submit(origin, `{"Op":"tap","X":1560}`) != 400 || submit(origin, `{"Op":"other"}`) != 400 {
		t.Fatal("bounds")
	}
	dup := `{"Op":"tap","ID":"dual-1"}`
	if submit(origin, dup) != 204 || submit(origin, dup) != 204 || len(s.input) != 1 || (<-s.input).Op != "tap" {
		t.Fatal("duplicate input")
	}
	out := make(chan string, 10)
	go s.dispatch(ctx, func(e gesture) error { out <- e.Op; return nil })
	if submit(origin, down) != 204 || <-out != "down" {
		t.Fatal("down")
	}
	select {
	case op := <-out:
		if op != "cancel" {
			t.Fatal(op)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stuck")
	}
	if submit(origin, down) != 204 || <-out != "down" {
		t.Fatal("down")
	}
	s.allowed.Store(false)
	select {
	case op := <-out:
		if op != "cancel" {
			t.Fatal(op)
		}
	case <-time.After(time.Second):
		t.Fatal("revocation")
	}
}
