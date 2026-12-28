package main

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type gesture struct {
	ID      string
	Op      string
	X, Y, N int
}

func (s *session) touch(w http.ResponseWriter, r *http.Request) {
	scheme := "http://"
	if r.TLS != nil {
		scheme = "https://"
	}
	if r.Method != "POST" || r.Header.Get("Origin") != scheme+r.Host || r.Header.Get("X-Mi9") != "touch" || !s.allowed.Load() {
		http.Error(w, "disabled", 403)
		return
	}
	var e gesture
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
	dec.DisallowUnknownFields()
	if dec.Decode(&e) != nil || e.X < 0 || e.Y < 0 || e.X >= s.d.W || e.Y >= s.d.H || e.N < -4 || e.N > 4 {
		http.Error(w, "invalid", 400)
		return
	}
	switch e.Op {
	case "tap", "right", "down", "move", "up", "cancel", "scroll":
	default:
		http.Error(w, "invalid", 400)
		return
	}
	if time.Now().Unix()-s.last.Load() > 4 {
		http.Error(w, "stale", 409)
		return
	}
	if e.ID != "" {
		if len(e.ID) > 64 {
			http.Error(w, "invalid", 400)
			return
		}
		s.touchMu.Lock()
		defer s.touchMu.Unlock()
		if s.touches == nil {
			s.touches = map[string]time.Time{}
		}
		for k, t := range s.touches {
			if time.Since(t) > 65*time.Second {
				delete(s.touches, k)
			}
		}
		if _, exists := s.touches[e.ID]; exists {
			w.WriteHeader(204)
			return
		}
	}
	select {
	case s.input <- e:
		if e.ID != "" {
			s.touches[e.ID] = time.Now()
		}
		w.WriteHeader(204)
	case <-time.After(180 * time.Millisecond):
		http.Error(w, "busy", 503)
	case <-s.ctx.Done():
		w.WriteHeader(410)
	case <-r.Context().Done():
		return
	}
}

// Release a held button on disconnect, desktop revocation or missing heartbeat.
func (s *session) dispatch(ctx context.Context, emit func(gesture) error) {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	held := false
	var last time.Time
	release := func() {
		if held {
			emit(gesture{Op: "cancel"})
			held = false
		}
	}
	defer release()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !s.allowed.Load() || time.Since(last) > 1200*time.Millisecond {
				release()
			}
		case e := <-s.input:
			if !s.allowed.Load() || e.Op == "cancel" {
				release()
				continue
			}
			if (e.Op == "move" || e.Op == "up") && !held {
				continue
			}
			if e.Op != "move" && e.Op != "up" {
				release()
			}
			if e.Op == "down" {
				held = true
			}
			if err := emit(e); err != nil {
				s.allowed.Store(false)
				release()
				continue
			}
			if e.Op == "up" {
				held = false
			}
			last = time.Now()
		}
	}
}
