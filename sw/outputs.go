package main

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// A Livewire terminal advertises a single list of sources. The senders read
// immutable snapshots, so closing a worker never waits for the control lock.
type outputListing struct {
	sources []outputConfig
	leader  int
	version uint32
}
type outputBank struct {
	mu       sync.Mutex
	items    [3]*audioOutput
	listing  atomic.Pointer[outputListing]
	sequence atomic.Uint32
}

func newOutputBank(rx *AudioHub, rec *Recorder, enabled bool, dir string) *outputBank {
	b := new(outputBank)
	b.sequence.Store(rand.Uint32())
	for i, h := range []*AudioHub{rx, rec.feeds[0], rec.feeds[1]} {
		b.items[i] = loadOutput(h, enabled, dir, b, i)
	}
	b.refresh()
	return b
}
func (b *outputBank) refresh() {
	ad := &outputListing{leader: -1, version: rand.Uint32()}
	for i, o := range b.items {
		if o.running != nil && !o.running.failed.Load() && o.cfg.Ptime == 5 {
			if ad.leader < 0 {
				ad.leader = i
			}
			ad.sources = append(ad.sources, o.cfg)
		}
	}
	b.listing.Store(ad)
}
func (b *outputBank) duplicate(index, channel int) bool {
	for i, o := range b.items {
		if i != index && o != nil && o.cfg.Enabled && o.cfg.Channel == channel {
			return true
		}
	}
	return false
}
func (b *outputBank) handle(w http.ResponseWriter, r *http.Request) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var idx int
	switch r.URL.Query().Get("source") {
	case "", "RX1":
	case "A":
		idx = 1
	case "B":
		idx = 2
	default:
		apiErr(w, 400, "Unknown audio source")
		return
	}
	b.items[idx].handle(w, r)
	if r.Method == http.MethodPost {
		b.refresh()
	}
}
func (b *outputBank) rebind(ip net.IP) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.items {
		o.rebind(ip)
	}
	b.refresh()
}
func (b *outputBank) shutdown() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, o := range b.items {
		o.shutdown()
	}
}
func (h *AudioHub) sending() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.output != nil
}

// A/B remain tuned when MP3 recording stops. Starting a recording on the
// same frequency must leave the on-air audio FIFO and phase uninterrupted.
func (a *Recorder) initTuners() {
	a.tuning = filepath.Join(filepath.Dir(a.dir), "tuners.json")
	var f [2]float64
	b, e := os.ReadFile(a.tuning)
	if e == nil && json.Unmarshal(b, &f) == nil && validFreq(f[0]) && validFreq(f[1]) {
		for k, v := range f {
			a.states[k].Freq = v
		}
	}
	for k, v := range a.states {
		a.hw.set(12+4*k, stepFor(v.Freq))
	}
}
func (a *Recorder) tuneLocked(k int, freq float64) error {
	if !validFreq(freq) {
		return errors.New("Допустимы 87,5-108 МГц")
	}
	if a.updating || a.jobs[k] != nil {
		return errors.New("Канал занят")
	}
	if a.states[k].Freq == freq {
		return nil
	}
	if a.hw != nil {
		a.hw.set(12+4*k, stepFor(freq))
	}
	a.states[k].Freq = freq
	a.settle[k] = time.Now().Add(160 * time.Millisecond)
	a.filters[k] = monoInterpolator{}
	if h := a.feeds[k]; h != nil {
		h.flush()
	}
	return nil
}
func (a *Recorder) saveTuners() error {
	if a.tuning == "" {
		return nil
	}
	a.tuningMu.Lock()
	defer a.tuningMu.Unlock()
	a.mu.Lock()
	f := [2]float64{a.states[0].Freq, a.states[1].Freq}
	a.mu.Unlock()
	buf, _ := json.Marshal(f)
	if old, e := os.ReadFile(a.tuning); e == nil && string(old) == string(buf) {
		return nil
	}
	return storeFile(a.tuning, buf, false)
}

// 32 kHz mono -> 64 kHz dual mono for the shared 64 -> 48 kHz RTP engine.
// Even phases are delayed originals, odd phases are interpolated halfway
// between adjacent samples with a symmetric windowed sinc.
type monoInterpolator struct {
	history [32]float64
	pos     int
}

var halfPhase = func() (w [16]float64) {
	var sum float64
	for i := range w {
		t := float64(i) + 0.5
		w[i] = math.Sin(math.Pi*t) / (math.Pi * t) * (.42 + .5*math.Cos(math.Pi*t/16) + .08*math.Cos(math.Pi*t/8))
		sum += 2 * w[i]
	}
	for i := range w {
		w[i] /= sum
	}
	return
}()

func (m *monoInterpolator) stereo(src []byte) []byte {
	out := make([]byte, len(src)*4)
	for n := 0; n < len(src); n += 2 {
		j := m.pos
		m.history[j] = float64(int16(binary.LittleEndian.Uint16(src[n:])))
		m.pos = (j + 1) & 31
		even := uint16(int16(m.history[(j-16)&31]))
		var x float64
		for i, tap := range halfPhase {
			x += tap * (m.history[(j-16-i)&31] + m.history[(j-15+i)&31])
		}
		odd := uint16(int16(max(-32768, min(32767, math.Round(x)))))
		binary.LittleEndian.PutUint32(out[n*4:], uint32(even)*65537)
		binary.LittleEndian.PutUint32(out[n*4+4:], uint32(odd)*65537)
	}
	return out
}
