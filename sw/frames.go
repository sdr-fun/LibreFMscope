package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// Length-prefixed HTTP stream. Header is JSON, arrays are signed Q8.7
// little endian. One serialization, at most one waiting frame per viewer.
type Frames struct {
	hires   atomic.Int32
	mu      sync.Mutex
	clients map[chan []byte]bool
}

func newFrames() *Frames { return &Frames{clients: make(map[chan []byte]bool)} }
func pack(st Status) []byte {
	m := &st.Stats
	fields := []*[]float64{&st.Wide, &m.RFSpectrum, &m.MPXSpectrum, &m.MPXAverage, &m.Histogram, &m.HistogramAverage, &m.Waveform, &m.AudioLeft, &m.AudioRight, &m.AudioDifference}
	a := make([][]float64, len(fields))
	for i, x := range fields {
		a[i] = *x
		*x = nil
	}
	h, e := json.Marshal(st)
	if e != nil {
		return nil
	}
	out := make([]byte, 8, 18000)
	binary.LittleEndian.PutUint32(out[4:], uint32(len(h)))
	out = append(out, h...)
	for _, v := range a {
		out = binary.LittleEndian.AppendUint16(out, uint16(len(v)))
		for _, x := range v {
			out = binary.LittleEndian.AppendUint16(out, uint16(int16(math.Round(min(255.99, max(-256., x))*128))))
		}
	}
	binary.LittleEndian.PutUint32(out, uint32(len(out)))
	return out
}
func (b *Frames) push(st Status) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.clients) == 0 || st.Stats.Updated == "" {
		return
	}
	msg := pack(st)
	if len(msg) == 0 {
		return
	}
	var high []byte
	for ch, detail := range b.clients {
		payload := msg
		if detail && len(st.Stats.detail) == 2*8192 {
			if high == nil {
				high = make([]byte, len(msg), len(msg)+16384)
				copy(high, msg)
				high = append(high, st.Stats.detail...)
				binary.LittleEndian.PutUint32(high, uint32(len(high)))
			}
			payload = high
		}
		select {
		case <-ch:
		default:
		}
		ch <- payload
	}
}
func (b *Frames) stream(w http.ResponseWriter, r *http.Request) {
	// A board without a battery-backed RTC boots near the Unix epoch.
	// Apply a one-time display offset only, without modifying Linux time.
	if ms, err := strconv.ParseInt(r.URL.Query().Get("now"), 10, 64); err == nil && ms >= 1704067200000 && ms < 4102444800000 && time.Now().Year() < 2024 {
		clockShift.CompareAndSwap(0, ms-time.Now().UnixMilli())
	}
	ch := make(chan []byte, 1)
	b.mu.Lock()
	if len(b.clients) >= 6 {
		b.mu.Unlock()
		http.Error(w, "viewer limit", 503)
		return
	}
	detail := r.URL.Query().Get("fft") == "8192"
	if detail {
		b.hires.Add(1)
	}
	b.clients[ch] = detail
	b.mu.Unlock()
	defer func() {
		b.mu.Lock()
		delete(b.clients, ch)
		if detail {
			b.hires.Add(-1)
		}
		b.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	rc := http.NewResponseController(w)
	_ = rc.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_ = rc.SetWriteDeadline(time.Now().Add(2 * time.Second))
			if _, e := w.Write(msg); e != nil {
				return
			}
			if rc.Flush() != nil {
				return
			}
			_ = rc.SetWriteDeadline(time.Time{})
		}
	}
}

var clockShift atomic.Int64

func stationTime(t time.Time) time.Time {
	return t.Add(time.Duration(clockShift.Load()) * time.Millisecond)
}

