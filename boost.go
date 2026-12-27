package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// The USB reader owns frame order. A bounded side queue cannot stall capture.
type lane struct {
	client string
	chunks chan []byte
}
type fragment struct {
	id      uint32
	payload []byte
}
type measurements struct {
	FPS, Mbps, USB, WiFi, USBms, WiFims, Wait float64
	Split, Repairs                            int
	Failure                                   string
}
type boostState struct {
	refresh                 chan struct{}
	performance             atomic.Bool
	side                    *lane
	history                 [32]fragment
	nextID                  uint32
	stats                   measurements
	share                   int
	suspend                 time.Time
	splitCount, repairCount uint64
	touchMu                 sync.Mutex
	touches                 map[string]time.Time
}

func (s *session) sampleStats(raw string) {
	var m measurements
	if raw == "" || len(raw) > 700 || json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	s.stats = m
	if m.Repairs > 0 || m.WiFims > 65 || m.Wait > 22 {
		s.suspend = time.Now().Add(4 * time.Second)
		s.share = 10
	} else if m.WiFims > 30 || m.Wait > 9 {
		s.share = 12
	} else if m.Wait > 3 || m.WiFims > 15 {
		s.share = 20
	} else {
		s.share = min(40, max(25, s.share+5))
	}
}
func (s *session) split(client string, kind byte, frame []byte) (byte, []byte) {
	if client == "" || !s.performance.Load() || len(frame) < 24*1024 {
		return kind, frame
	}
	s.Lock()
	defer s.Unlock()
	if s.side == nil || s.side.client != client || time.Now().Before(s.suspend) || time.Now().Unix()-s.backupAt >= 6 {
		return kind, frame
	}
	share := s.share
	if share == 0 {
		share = 25
	}
	n := len(frame) * share / 100
	s.nextID++
	id := s.nextID
	payload := make([]byte, 4+n)
	binary.BigEndian.PutUint32(payload, id)
	copy(payload[4:], frame[len(frame)-n:])
	select {
	case s.side.chunks <- payload:
		s.history[id%32] = fragment{id, payload[4:]}
		s.splitCount++
		head := make([]byte, 9+len(frame)-n)
		head[0] = kind
		binary.BigEndian.PutUint32(head[1:], id)
		binary.BigEndian.PutUint32(head[5:], uint32(len(frame)))
		copy(head[9:], frame[:len(frame)-n])
		return 'S', head
	default:
		return kind, frame
	}
}
func (s *session) repair(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseUint(r.URL.Query().Get("part"), 10, 32)
	s.Lock()
	f := s.history[id%32]
	if err != nil || id == 0 || f.id != uint32(id) {
		s.Unlock()
		http.NotFound(w, r)
		return
	}
	s.suspend = time.Now().Add(4 * time.Second)
	s.repairCount++
	s.Unlock()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(f.payload)
}
func (s *session) auxiliary(w http.ResponseWriter, r *http.Request, write func(byte, []byte) error) {
	client := r.URL.Query().Get("client")
	if len(client) != 32 || !s.performance.Load() {
		http.NotFound(w, r)
		return
	}
	ch := &lane{client, make(chan []byte, 3)}
	s.Lock()
	s.side = ch
	s.Unlock()
	defer func() {
		s.Lock()
		if s.side == ch {
			s.side = nil
		}
		s.Unlock()
	}()
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	sent := -1
	for {
		s.Lock()
		x, y, m, changed, ok := s.x, s.y, s.moves, s.moved, s.side == ch
		s.Unlock()
		if !s.performance.Load() || !ok {
			return
		}
		if sent != m {
			if write('P', []byte(fmt.Sprintf("%d %d %d", x, y, m))) != nil {
				return
			}
			sent = m
		}
		select {
		case p := <-ch.chunks:
			if write('B', p) != nil {
				return
			}
		case <-ticker.C:
			if write('H', nil) != nil {
				return
			}
		case <-changed:
		case <-r.Context().Done():
			return
		case <-s.ctx.Done():
			return
		}
	}
}
