package main

import (
	"bytes"
	"encoding/binary"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSplitRepair(t *testing.T) {
	s := new(session)
	s.performance.Store(true)
	s.backupAt = time.Now().Unix()
	s.side = &lane{"viewer", make(chan []byte, 1)}
	data := bytes.Repeat([]byte("123456789"), 8000)
	if k, _ := s.split("other", 'K', data); k != 'K' {
		t.Fatal("wrong viewer")
	}
	k, head := s.split("viewer", 'K', data)
	if k != 'S' || head[0] != 'K' || binary.BigEndian.Uint32(head[5:]) != uint32(len(data)) {
		t.Fatal("split")
	}
	if k, _ := s.split("viewer", 'D', data); k != 'D' {
		t.Fatal("full queue")
	}
	tail := <-s.side.chunks
	if !bytes.Equal(head[1:5], tail[:4]) || !bytes.Equal(append(head[9:], tail[4:]...), data) {
		t.Fatal("payload")
	}
	w := httptest.NewRecorder()
	s.repair(w, httptest.NewRequest("GET", "/repair?part=1", nil))
	if !bytes.Equal(w.Body.Bytes(), tail[4:]) || s.repairCount != 1 {
		t.Fatal("repair")
	}
	if k, _ := s.split("viewer", 'D', data); k != 'D' {
		t.Fatal("cooldown")
	}
}
