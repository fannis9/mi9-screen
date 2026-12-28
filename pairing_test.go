package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestAPKPair(t *testing.T) {
	dir := t.TempDir()
	sessionForTest := func() *session {
		p, err := newAPKPair("192.168.1.2", dir)
		if err != nil {
			t.Fatal(err)
		}
		return &session{ctx: context.Background(), host: "192.168.1.2:47193", lan: true, apk: p, path: "/" + key() + "/", streamState: streamState{prefer: true}}
	}
	s := sessionForTest()
	join := func(body string, want int) map[string]string {
		r := httptest.NewRequest("POST", "https://"+s.host+"/join", strings.NewReader(body))
		r.Header.Set("X-Mi9", "native")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("got %d want %d", w.Code, want)
		}
		m := map[string]string{}
		if want == 200 {
			if json.Unmarshal(w.Body.Bytes(), &m) != nil || m["path"] != s.path {
				t.Fatal("join response")
			}
		}
		return m
	}
	get := func(secure bool, want int) {
		r := httptest.NewRequest("GET", "http://"+s.host+s.path+"android", nil)
		if secure {
			r.TLS = &tls.ConnectionState{}
		}
		r.Header.Set("X-Mi9", "native")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal("unexpected config access", w.Code)
		}
	}
	get(true, 404)
	join(`{"code":"wrong"}`, 403)
	body := `{"remember":true,"code":"` + s.apk.code + `"}`
	m := join(body, 200)
	get(false, 404)
	get(true, 200)
	join(body, 410)
	pin := s.apk.pin
	s = sessionForTest()
	if pin != s.apk.pin || len(m["token"]) != 40 {
		t.Fatal("missing identity")
	}
	join(`{"token":"`+m["token"]+`"}`, 200)
	get(true, 200)
	s = sessionForTest()
	s.apk.expires = time.Now().Add(-time.Second)
	join(`{"code":"`+s.apk.code+`"}`, 410)
}

func TestNearbyPhone(t *testing.T) {
	if os.Getenv("MI9_NEARBY_TEST") != "1" {
		t.Skip("requires phone waiting for pairing")
	}
	ips := networks()
	if len(ips) != 1 {
		t.Fatal("select one network")
	}
	found := phones(context.Background(), ips[0])
	if len(found) != 1 {
		t.Fatal("phones found", len(found))
	}
	for id, addr := range found {
		if err := invite(context.Background(), id, addr, "mi9screen:1:"+ips[0]+":ABCDEFGHIJKLMNOPQRSTUVWX"); err != nil {
			t.Fatal("invitation failed")
		}
	}
}
