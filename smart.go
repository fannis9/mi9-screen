package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Only the USB page receives session keys. The standby listener serves no HTML.
type standby struct {
	sync.Mutex
	address  string
	down, up cipher.AEAD
	config   string
	recent   map[string]time.Time
}

func newStandby(addr string) *standby {
	a, b := make([]byte, 32), make([]byte, 32)
	rand.Read(a)
	rand.Read(b)
	enc := base64.StdEncoding.EncodeToString
	x, _ := aes.NewCipher(a)
	y, _ := aes.NewCipher(b)
	down, _ := cipher.NewGCMWithRandomNonce(x)
	up, _ := cipher.NewGCMWithRandomNonce(y)
	return &standby{address: addr, down: down, up: up, recent: make(map[string]time.Time),
		config: fmt.Sprintf(`{"url":"http://%s/link","down":"%s","up":"%s"}`, addr, enc(a), enc(b))}
}
func (s *session) wireless(w http.ResponseWriter, r *http.Request) {
	b := s.backup
	headers(w)
	s.Lock()
	origin := "http://" + s.host
	s.Unlock()
	if r.Host != b.address || r.URL.Path != "/link" || r.Header.Get("Origin") != origin || s.ctx.Err() != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	if r.Method == "OPTIONS" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1400))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	raw, err := b.up.Open(nil, nil, payload, nil)
	var q struct {
		Path, ID, Codec, Body, Client, Metrics string
		At                                     int64
		Avc                                    bool
	}
	if err != nil || json.Unmarshal(raw, &q) != nil || len(q.ID) != 32 || time.Since(time.UnixMilli(q.At)).Abs() > 30*time.Second {
		http.NotFound(w, r)
		return
	}
	b.Lock()
	for k, t := range b.recent {
		if time.Since(t) > 65*time.Second {
			delete(b.recent, k)
		}
	}
	_, dup := b.recent[q.ID]
	if !dup {
		b.recent[q.ID] = time.Now()
	}
	b.Unlock()
	if dup {
		http.NotFound(w, r)
		return
	}
	v := r.URL.Query()
	v.Set("id", q.ID)
	v.Set("client", q.Client)
	v.Set("stats", q.Metrics)
	v.Set("codec", q.Codec)
	if q.Avc {
		v.Set("avc", "1")
	}
	r.URL.RawQuery = v.Encode()
	if q.Path == "ping" {
		w.Write(b.down.Seal(nil, nil, []byte("mi9-ready"), []byte(q.ID)))
		return
	}
	r.Body = io.NopCloser(bytes.NewBufferString(q.Body))
	r.Header.Set("Origin", "http://"+r.Host)
	r.Header.Set("X-Mi9", "touch")
	s.action(q.Path, w, r, true)
}
func setupStandby(s *session, ip string) error {
	valid := false
	for _, x := range networks() {
		if ip == x {
			valid = true
		}
	}
	if !valid {
		return fmt.Errorf("请指定内网地址")
	}
	ln, e := net.Listen("tcp4", net.JoinHostPort(ip, strconv.Itoa(47193)))
	if e != nil {
		return e
	}
	s.backup = newStandby(ln.Addr().String())
	srv := &http.Server{Handler: http.HandlerFunc(s.wireless), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 6 * time.Second, IdleTimeout: 10 * time.Second, MaxHeaderBytes: 8192}
	go srv.Serve(ln)
	go func() { <-s.ctx.Done(); srv.Close() }()
	return nil
}
