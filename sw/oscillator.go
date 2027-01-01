package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// LD v1 belongs to the oscillator, never the SD. The small, statically linked
// bridge uses the shared C implementation and only addresses U32 on AXI IIC.
type ldRecord struct {
	Slot     int  `json:"slot"`
	Saved    int  `json:"saved"`
	Auto     bool `json:"saved_auto"`
	Seq      int  `json:"seq"`
	Writable bool `json:"writable"`
	Writes   int  `json:"writes"`
	image    string
}

func readLD(args ...string) (ldRecord, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "/bin/fm-ld", args...).Output()
	var nv ldRecord
	if err != nil {
		return nv, err
	}
	var a, w int
	n, e := fmt.Sscan(string(output), &nv.Slot, &nv.Saved, &a, &nv.Seq, &w, &nv.Writes, &nv.image)
	if n != 7 || e != nil || len(nv.image) != 32 || nv.Slot < -1 || nv.Slot > 1 || nv.Saved < -1 || nv.Saved > 4095 ||
		(nv.Slot < 0) != (nv.Saved < 0) || a < 0 || a > 1 || w < 0 || w > 1 {
		return ldRecord{}, fmt.Errorf("invalid LD response")
	}
	nv.Auto = a != 0
	nv.Writable = w != 0
	return nv, nil
}
func storeLD(nv ldRecord, code int, auto bool) (ldRecord, error) {
	mode := "0"
	if auto {
		mode = "1"
	}
	v, err := readLD(nv.image, fmt.Sprint(code), mode)
	if err != nil || !v.Writable || v.Saved != code || v.Auto != auto || v.Writes != 1 {
		return nv, fmt.Errorf("LD write or verification failed")
	}
	v.Writes += nv.Writes
	return v, nil
}

type clockView struct {
	Available bool     `json:"available"`
	Code      int      `json:"code"`
	Auto      bool     `json:"auto"`
	Phase     string   `json:"phase"`
	Stable    int      `json:"stable"`
	ErrorPPM  *float64 `json:"error_ppm"`
	Slope     float64  `json:"ppm_per_code"`
	Storage   string   `json:"storage"`
	ldRecord
}

type oscillator struct {
	locked atomic.Bool // Read by the frame producer without waiting on I2C.
	mu     sync.Mutex
	clockView
	write                   func(int) bool
	save                    func(ldRecord, int, bool) (ldRecord, error)
	lastSave, changed, edge time.Time
	last                    int
	skip                    bool
	sum, count, previous    int
	probe                   int
	baseline                float64
	failed, pendingMode     bool
	steps                   int
	guard                   [12]int
	guardN                  int
	tracking                bool
	retries                 int
}

// Gate the command with both hardware IDs. FMscope's register differs from
// REF1. The FPGA supplies the two trailing zero bits in the SPI transfer.
func (p *hardware) trim(code int) bool {
	if code < 0 || code > 4095 || p.get(40) != 0x464d0201 || p.get(76) != 0x4c454431 || p.get(4)&1 == 0 {
		return false
	}
	want := uint32(code)<<4 | 8
	if p.get(60)&0xfffc == want {
		return true
	}
	if p.get(60)&4 != 0 {
		return false
	}
	p.set(76, 0xdac01000|uint32(code))
	for i := 0; i < 8; i++ {
		time.Sleep(time.Millisecond)
		if p.get(60)&0xfffc == want {
			return true
		}
	}
	return false
}

// Load before enabling the sample path. A hot restart without LD storage
// preserves a known DAC command. A clean blank board starts at midscale.
func (p *hardware) loadClock() {
	if p.get(40) != 0x464d0201 || p.get(76) != 0x4c454431 {
		return
	}
	nv, err := readLD()
	storage := "ready"
	if err != nil {
		nv = ldRecord{Slot: -1, Saved: -1}
		storage = "absent"
	} else if !nv.Writable {
		storage = "protected"
	}
	code, auto := 2048, true
	if nv.Slot >= 0 {
		code, auto = nv.Saved, nv.Auto
	} else if v := p.get(60); !nv.Writable && v&8 != 0 {
		code = int(v>>4) & 4095
	}
	p.clock = &oscillator{clockView: clockView{Available: true, Auto: auto, Code: code, ldRecord: nv, Storage: storage}, write: p.trim, save: storeLD, last: -1, skip: true}
}

func (c *oscillator) restart() {
	c.locked.Store(false)
	c.Stable, c.sum, c.count, c.previous, c.probe = 0, 0, 0, 0, 0
	c.skip = true
	c.guardN = 0
	c.tracking = false
	c.ErrorPPM = nil
}
func (c *oscillator) fail(reason string) {
	c.restart()
	c.Phase = reason
	c.failed = true
}
func (c *oscillator) apply(now time.Time, code int, auto bool) bool {
	if !c.write(code) {
		c.fail("dac")
		c.Code = -1
		return false
	}
	c.pendingMode = c.pendingMode || c.Auto != auto
	c.Code, c.Auto, c.failed, c.steps = code, auto, false, 0
	c.changed = now
	c.retries = 0
	c.restart()
	c.Phase = "manual"
	if auto {
		c.Phase = "waiting"
	}
	return true
}
func (c *oscillator) persist(now time.Time) {
	if c.failed || !c.Writable || now.Sub(c.changed) < 1300*time.Millisecond {
		return
	}
	code := c.Code
	if c.Auto {
		if c.Phase == "hold" && c.pendingMode && c.Slot >= 0 && !c.ldRecord.Auto {
			code = c.Saved // preserve the confirmed manual value when switching offline
		} else if c.Stable < 3 || c.Phase != "stable" {
			return
		}
		if c.ldRecord.Auto && !c.lastSave.IsZero() && now.Sub(c.lastSave) < 15*time.Minute {
			return
		}
	}
	if c.Saved == code && c.ldRecord.Auto == c.Auto {
		c.pendingMode = false
		return
	}
	v, err := c.save(c.ldRecord, code, c.Auto)
	if err != nil {
		c.Writable = false
		c.Storage = "fault"
		return
	}
	c.ldRecord = v
	c.pendingMode = false
	c.lastSave = now
}

// A cold or reconnecting 10 MHz source can drift by several ppm per
// second. D10 alone is insufficient to qualify it as a trim reference.
// Test both instantaneous spread and drift between four-gate means.
func (c *oscillator) quiet(n int) bool {
	if c.guardN == len(c.guard) {
		copy(c.guard[:], c.guard[1:])
		c.guardN--
	}
	c.guard[c.guardN] = n
	c.guardN++
	lo, hi := n, n
	for _, x := range c.guard[:c.guardN] {
		lo = min(lo, x)
		hi = max(hi, x)
	}
	quiet := hi-lo <= 4
	if c.guardN == len(c.guard) {
		var blocks [3]int
		for j, x := range c.guard {
			blocks[j/4] += x
		}
		quiet = quiet && max(blocks[0], blocks[1], blocks[2])-min(blocks[0], blocks[1], blocks[2]) <= 6
	}
	if !quiet {
		c.tracking = false
		c.probe = 0
		c.previous = 0
		c.Stable = 0
	}
	if !c.tracking {
		if !quiet || c.guardN < len(c.guard) {
			c.count, c.sum = 0, 0
			c.ErrorPPM = nil
			c.Phase = "warming"
			return false
		}
		c.tracking = true
		// Count the last four complete samples of the qualified interval.
		c.sum = c.guard[8] + c.guard[9] + c.guard[10]
		c.count = 3
	}
	return true
}

// Four distinct complete 10 MHz gates at 30.72 MS/s give 0.00814 ppm
// resolution. Never use a partial gate or a repeated frame as a sample.
func (c *oscillator) sample(now time.Time, seq int, samples int, valid, paused bool) {
	if c.failed {
		return
	}
	fresh := c.last != seq
	gap := fresh && c.last >= 0 && seq != (c.last+1)&255
	if fresh {
		c.last = seq
		c.edge = now
	}
	valid = valid && now.Sub(c.edge) < 1500*time.Millisecond && samples >= 30720000-3072 && samples <= 30720000+3072
	// Reports and scans freeze DAC writes, not frequency observation.
	// Keep tracking a qualified oscillator until the measurement drifts.
	if !valid || gap || (paused && c.Phase != "stable") || !c.Auto {
		c.restart()
		switch {
		case !c.Auto:
			c.Phase = "manual"
		case !valid:
			c.Phase = "hold"
		case paused:
			c.Phase = "paused"
		default:
			c.Phase = "waiting"
		}
		return
	}
	if !fresh {
		return
	}
	if c.skip {
		c.skip = false
		c.Phase = "measuring"
		return
	}
	if !c.quiet(samples - 30720000) {
		return
	}
	c.sum += samples - 30720000
	c.count++
	if c.count != 4 {
		return
	}
	ppm := float64(c.sum) / (4 * 30.72)
	c.ErrorPPM = &ppm
	c.sum, c.count = 0, 0
	// Measure the local gain and polarity from an actual move. A small DAC
	// step can quantize to zero on 8-bit boards, so only learn from >=16 codes.
	if c.probe != 0 {
		slope := (ppm - c.baseline) / float64(c.probe)
		if math.Abs(slope) < .001 || math.Abs(slope) > .05 || c.Slope*slope < 0 {
			// A reference step coincident with the DAC command can
			// corrupt a slope estimate. Requalify once before latching.
			if c.retries == 0 {
				c.retries++
				c.restart()
				c.Phase = "warming"
			} else {
				c.fail("response")
			}
			return
		}
		c.retries = 0
		if c.Slope == 0 {
			c.Slope = slope
		} else {
			c.Slope = .75*c.Slope + .25*slope
		}
		c.probe = 0
	}
	if math.Abs(ppm) <= .08 {
		c.previous = 0
		c.steps = 0
		c.Stable = min(3, c.Stable+1)
		c.Phase = "confirming"
		if c.Stable == 3 {
			c.Phase = "stable"
		}
		return
	}
	c.Stable = 0
	if paused {
		c.restart()
		c.Phase = "paused"
		return
	}
	c.Phase = "measuring"
	sign := 1
	if ppm < 0 {
		sign = -1
	}
	if math.Abs(ppm) < .16 && c.previous != sign {
		c.previous = sign
		return
	}
	c.previous = 0
	// Begin with a bounded 32-code probe. No other board's trim or measured
	// slope is used. Limit tracking speed and reject a non-responsive DAC.
	step := -32 * sign
	if c.Slope == 0 {
		if c.Code+step < 0 || c.Code+step > 4095 {
			step = -step
		}
	} else {
		step = max(-96, min(96, int(math.Round(-.8*ppm/c.Slope))))
	}
	target := max(0, min(4095, c.Code+step))
	if target == c.Code || c.steps >= 60 {
		c.fail("range")
		return
	}
	if !c.write(target) {
		c.Code = -1
		c.fail("dac")
		return
	}
	if math.Abs(float64(target-c.Code)) >= 16 {
		c.probe = target - c.Code
		c.baseline = ppm
	}
	c.Code = target
	c.guardN = 0
	c.steps++
	c.skip = true
	c.changed = now
	c.Phase = "adjusting"
}

// The controller runs without browsers. No I2C, filesystem or SPI waits on
// the audio path. Serialize adjustments with measurement start and shutdown.
func (s *State) clockLoop() {
	p := s.pl
	c := p.clock
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for range tick.C {
		s.settingsLock.Lock()
		s.mu.RLock()
		stop, paused := s.installing, s.audit.active != nil || s.scanning
		s.mu.RUnlock()
		if !stop {
			c.mu.Lock()
			a := p.get(60)
			n := p.get(64)
			b := p.get(60)
			now := time.Now()
			if a == b {
				if a&8 == 0 || int(a>>4)&4095 != c.Code {
					c.fail("dac")
				}
				c.sample(now, int(a>>16)&255, int(n), a&1 != 0, paused)
				c.locked.Store(c.Auto && c.Phase == "stable" && c.Stable == 3)
				if !paused {
					c.persist(now)
				}
			}
			c.mu.Unlock()
		}
		s.settingsLock.Unlock()
	}
}
func (s *State) clockAPI(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if s.pl == nil || s.pl.clock == nil {
		if r.Method == http.MethodGet {
			jsonReply(w, clockView{})
			return
		}
		apiErr(w, 409, "Clock controller unavailable")
		return
	}
	c := s.pl.clock
	if r.Method == http.MethodPost {
		var q struct {
			Auto *bool `json:"auto"`
			Code *int  `json:"code"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256))
		d.DisallowUnknownFields()
		if d.Decode(&q) != nil || q.Auto == nil || (!*q.Auto && (q.Code == nil || *q.Code < 0 || *q.Code > 4095)) || (*q.Auto && q.Code != nil) {
			apiErr(w, 400, "Expected auto or manual code 0-4095")
			return
		}
		s.settingsLock.Lock()
		defer s.settingsLock.Unlock()
		s.mu.RLock()
		busy := s.installing || s.audit.active != nil || s.scanning
		s.mu.RUnlock()
		if busy {
			apiErr(w, 409, "Настройки зафиксированы на время замера или обновления")
			return
		}
		c.mu.Lock()
		code := c.Code
		if q.Code != nil {
			code = *q.Code
		} else if code < 0 {
			code = 2048
		}
		ok := c.apply(time.Now(), code, *q.Auto)
		c.mu.Unlock()
		if !ok {
			apiErr(w, 503, "DAC verification failed")
			return
		}
	} else if r.Method != http.MethodGet {
		apiErr(w, 405, "GET/POST only")
		return
	}
	c.mu.Lock()
	view := c.clockView
	c.mu.Unlock()
	jsonReply(w, view)
}
