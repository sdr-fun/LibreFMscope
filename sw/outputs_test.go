package main

import (
	"bytes"
	"encoding/binary"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestArchiveFeeds(t *testing.T) {
	a := newRecorder(t.TempDir())
	b := newOutputBank(NewAudioHub(), a, false, t.TempDir())
	for _, o := range b.items {
		if o.cfg.Enabled || o.running != nil {
			t.Fatal(o.cfg)
		}
	}
	// Two distinct hardware taps, no recorder jobs or external sockets.
	var words [4096]uint32
	for j := 0; j < len(words); j += 8 {
		words[j+2] = 1234 << 16
		words[j+3] = 5555 << 16
	}
	for _, h := range a.feeds {
		h.output = &audioRun{in: make(chan []byte, 2)}
	}
	a.audio(words[:], new([2]float64), new([2]float64))
	var peak [2]int16
	for i, h := range a.feeds {
		if len(h.output.in) != 1 {
			t.Fatal("missing PCM", i)
		}
		out := <-h.output.in
		if len(out) != 4096 {
			t.Fatal(len(out))
		}
		for j := 0; j < len(out); j += 4 {
			x := binary.LittleEndian.Uint16(out[j:])
			if x != binary.LittleEndian.Uint16(out[j+2:]) {
				t.Fatal("mono mismatch")
			}
			peak[i] = max(peak[i], int16(x))
		}
	}
	if peak[0] <= 0 || peak[1] < peak[0]*3 {
		t.Fatal(peak)
	}
	b.items[0].cfg.Enabled = true
	b.items[1].available = true
	r := httptest.NewRequest("POST", "/api/aoip?source=A", strings.NewReader(`{"enabled":true,"channel":9126,"ptime":5,"name":"A"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	b.handle(w, r)
	if w.Code != 409 || b.items[1].cfg.Enabled {
		t.Fatal(w.Code)
	}
	msg := livewireSources([]outputConfig{b.items[0].cfg, b.items[1].cfg, b.items[2].cfg}, net.IPv4(192, 168, 0, 126), 1, 2)
	for _, key := range []string{"S001", "S002", "S003", "LibreFMscope-A", "LibreFMscope-B"} {
		if !bytes.Contains(msg, []byte(key)) {
			t.Fatal(key)
		}
	}
}
