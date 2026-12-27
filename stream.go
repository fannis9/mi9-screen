package main

import (
	"encoding/binary"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

type streamState struct {
	prefer               bool
	video                atomic.Bool
	disable              chan struct{}
	group                [][]byte
	codec, decoder, link string
	backupAt             int64
	backup               *standby
}

func keyFrame(data []byte) bool {
	for i := 2; i+1 < len(data); i++ {
		if data[i] == 1 && data[i-1] == 0 && data[i-2] == 0 && data[i+1]&31 == 5 {
			return true
		}
	}
	return false
}
func (s *session) pushVideo(buf []byte, name string) {
	if !s.video.Load() {
		return
	}
	idr := keyFrame(buf)
	s.Lock()
	defer s.Unlock()
	if idr {
		s.group = nil
	} else if len(s.group) == 0 || len(s.group) >= 120 {
		return
	}
	s.codec = name
	s.frame = nil
	s.group = append(s.group, buf)
	s.seq++
	close(s.changed)
	s.changed = make(chan struct{})
}
func (s *session) downgrade() {
	if s.video.Swap(false) {
		close(s.disable)
	}
}
func (s *session) feed(w http.ResponseWriter, r *http.Request, wifi bool) {
	side := wifi && r.URL.Query().Get("side") == "1"
	if !side {
		s.Lock()
		if s.last.Load() == 0 && s.prefer && r.URL.Query().Get("avc") == "1" {
			s.video.Store(true)
		}
		s.Unlock()
		s.start()
		if s.video.Load() {
			select {
			case s.refresh <- struct{}{}:
			default:
			}
		}
		s.last.Store(time.Now().Unix())
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	rc := http.NewResponseController(w)
	var serial uint64
	write := func(kind byte, buf []byte) error {
		serial++
		header := make([]byte, 13)
		header[4] = kind
		binary.BigEndian.PutUint64(header[5:], serial)
		if wifi {
			body := append(header[4:13:13], buf...)
			buf = s.backup.down.Seal(nil, nil, body, []byte(r.URL.Query().Get("id")))
			header = header[:4]
		}
		binary.BigEndian.PutUint32(header, uint32(len(buf)+len(header)-4))
		rc.SetWriteDeadline(time.Now().Add(1500 * time.Millisecond))
		if _, err := w.Write(header); err != nil {
			return err
		}
		if len(buf) > 0 {
			if _, err := w.Write(buf); err != nil {
				return err
			}
		}
		return rc.Flush()
	}
	if err := write('H', nil); err != nil {
		return
	}
	if wifi && r.URL.Query().Get("side") == "1" {
		s.auxiliary(w, r, write)
		return
	}
	client := r.URL.Query().Get("client")
	picture := func(kind byte, b []byte) error {
		if !wifi && s.backup != nil {
			kind, b = s.split(client, kind, b)
		}
		return write(kind, b)
	}
	lastMode := -1
	tick := time.NewTicker(350 * time.Millisecond)
	defer tick.Stop()
	sent, moves := 0, -1
	for {
		s.Lock()
		seq, x, y, m := s.seq, s.x, s.y, s.moves
		changed, moved := s.changed, s.moved
		frame, g := s.frame, s.group
		s.Unlock()
		mode := 0
		if s.performance.Load() {
			mode = 1
		}
		if s.backup != nil && mode != lastMode {
			if write('M', []byte{byte(mode)}) != nil {
				return
			}
			lastMode = mode
		}
		if m != moves {
			if write('P', []byte(fmt.Sprintf("%d %d %d", x, y, m))) != nil {
				return
			}
			moves = m
		}
		if sent != seq {
			if frame != nil {
				if picture('J', frame) != nil {
					return
				}
			} else if len(g) > 0 {
				// Never skip dependent pictures. On reconnect replay the last short GOP.
				first := max(0, len(g)-(seq-sent))
				for _, b := range g[first:] {
					kind := byte('D')
					if keyFrame(b) {
						kind = 'K'
					}
					if picture(kind, b) != nil {
						return
					}
				}
			}
			sent = seq
		}
		select {
		case <-tick.C:
			if write('H', nil) != nil {
				return
			}
			s.last.Store(time.Now().Unix())
		case <-changed:
		case <-moved:
		case <-s.ctx.Done():
			write('E', nil)
			return
		case <-r.Context().Done():
			return
		}
	}
}
func (s *session) action(path string, w http.ResponseWriter, r *http.Request, wifi bool) {
	switch path {
	case "ping":
		fmt.Fprint(w, "mi9-ready")
	case "repair":
		if wifi {
			http.NotFound(w, r)
			return
		}
		s.repair(w, r)
	case "aux":
		if !wifi || !s.performance.Load() {
			http.NotFound(w, r)
			return
		}
		v := r.URL.Query()
		v.Set("side", "1")
		r.URL.RawQuery = v.Encode()
		s.feed(w, r, true)
	case "stream":
		s.feed(w, r, wifi)
	case "jpeg":
		s.downgrade()
		w.WriteHeader(204)
	case "report":
		s.Lock()
		s.sampleStats(r.URL.Query().Get("stats"))
		s.link = "USB"
		if s.backup != nil {
			if r.URL.Query().Get("warm") == "1" {
				s.backupAt = time.Now().Unix()
			} else {
				s.backupAt = 0
			}
		}
		if wifi {
			s.link = "Wi-Fi"
			s.backupAt = time.Now().Unix()
		} else if s.lan {
			s.link = "LAN"
		}
		switch r.URL.Query().Get("codec") {
		case "android":
			s.decoder = "Android MediaCodec H.264"
		case "android-jpeg":
			s.decoder = "Android JPEG"
		case "avc":
			s.decoder = "WebCodecs H.264"
		case "jpeg":
			s.decoder = "JPEG"
		}
		s.Unlock()
		w.WriteHeader(204)
	case "touch":
		s.touch(w, r)
	case "stop":
		w.WriteHeader(204)
		stopByUser(s)
	case "sharp", "fast":
		select {
		case s.mode <- path == "sharp":
			w.WriteHeader(204)
		default:
			http.Error(w, "busy", 409)
		}
	default:
		http.NotFound(w, r)
	}
}
func isAction(p string) bool {
	return strings.Contains(" ping stream report jpeg repair ", " "+p+" ") && p != ""
}
