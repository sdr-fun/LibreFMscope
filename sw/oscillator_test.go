package main

import (
	"fmt"
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func mockClock(t *testing.T) *oscillator {
	t.Helper()
	return &oscillator{clockView: clockView{Available: true, Storage: "ready", ldRecord: ldRecord{Saved: -1, Slot: -1, Writable: true}},
		last: -1, write: func(n int) bool { return n >= 0 && n <= 4095 }, save: func(v ldRecord, code int, a bool) (ldRecord, error) {
			v.Writes++
			v.Slot = (v.Slot + 1) & 1
			v.Saved = code
			v.Auto = a
			return v, nil
		}}
}
func TestAutoTrimAndHold(t *testing.T) {
	for _, slope := range []float64{.0089, -.009, .0075} {
		for _, quant := range []int{1, 16} {
			c := mockClock(t)
			now := time.Unix(1, 0)
			c.apply(now, 2048, true)
			for i := 0; i < 110; i++ {
				now = now.Add(time.Second)
				x := c.Code / quant * quant
				observed := 30720000 + int(math.Round(slope*float64(x-2284)*30.72))
				for j := 0; j < 10; j++ {
					c.sample(now, (240+i)&255, observed, true, false)
					c.persist(now)
				}
				if c.Writes > 0 && i < 17 {
					t.Fatal("unstable save", c.clockView)
				}
			}
			if c.Phase != "stable" || c.Writes != 1 || c.Saved != c.Code || !c.ldRecord.Auto || math.Abs(*c.ErrorPPM) > .08 || c.Slope*slope <= 0 {
				t.Fatal(slope, quant, c.clockView)
			}
			code := c.Code
			for i := 0; i < 40; i++ {
				now = now.Add(time.Second)
				c.sample(now, (240+109)&255, 30719920, true, false)
				c.persist(now)
			}
			if c.Code != code || c.Writes != 1 || c.Phase != "hold" || c.ErrorPPM != nil {
				t.Fatal("stale gate", c.clockView)
			}
			c.sample(now, 1, 30719920, false, false)
			if c.Code != code || c.Stable != 0 {
				t.Fatal("loss", c.clockView)
			}
			c.Phase = "stable"
			c.Stable = 3
			c.Code++
			c.persist(now)
			if c.Writes != 1 {
				t.Fatal("automatic wear limit")
			}
			c.persist(now.Add(16 * time.Minute))
			if c.Writes != 2 {
				t.Fatal("deferred save")
			}
		}
	}
}
func TestManualTrimAndStorage(t *testing.T) {
	c := mockClock(t)
	now := time.Unix(1, 0)
	for i := 0; i < 8; i++ {
		now = now.Add(600 * time.Millisecond)
		c.apply(now, i, false)
		c.persist(now.Add(1200 * time.Millisecond))
	}
	if c.Writes != 0 {
		t.Fatal("too soon")
	}
	c.persist(now.Add(1400 * time.Millisecond))
	c.persist(now.Add(2 * time.Second))
	if c.Writes != 1 || c.Saved != 7 || c.ldRecord.Auto {
		t.Fatal(c.clockView)
	}
	c.apply(now, 7, true)
	c.sample(now, 0, 0, false, false)
	c.persist(now.Add(2 * time.Second))
	if c.Saved != 7 || !c.ldRecord.Auto || c.Writes != 2 {
		t.Fatal("mode switch without reference", c.clockView)
	}
	c.save = func(ldRecord, int, bool) (ldRecord, error) { return ldRecord{}, fmt.Errorf("read back failed") }
	c.apply(now, 4095, false)
	c.persist(now.Add(2 * time.Second))
	if c.Writable || c.Storage != "fault" || c.Saved != 7 {
		t.Fatal(c.clockView)
	}
	c.save = nil
	c.apply(now, 0, false)
	c.persist(now.Add(2 * time.Second))
}

// Input error in counts at 30.72 MS/s during a real 10 MHz cold start.
// A single four-second average in this trace used to cause a false step.
func TestClockWarmupAndReturn(t *testing.T) {
	c := mockClock(t)
	now := time.Unix(1, 0)
	c.apply(now, 2048, true)
	seq := 255
	gate := func(n int) {
		seq = (seq + 1) & 255
		now = now.Add(time.Second)
		c.sample(now, seq, 30720000+n, true, false)
		c.persist(now)
	}
	for _, n := range []int{439, 438, 467, 13228, 421, 3771, 7007, 391, 377, 364, 350, 334, 311, 295, 279} {
		gate(n)
	}
	for n := 278; n >= -75; n -= 2 {
		gate(n)
	}
	if c.failed || c.Code != 2048 || c.Writes != 0 || c.Phase != "warming" {
		t.Fatal(c.clockView)
	}
	for i := 0; i < 80; i++ {
		gate(int(math.Round(float64(c.Code-2326) * .27)))
	}
	if c.failed || c.Phase != "stable" || c.Writes != 1 || math.Abs(*c.ErrorPPM) > .08 {
		t.Fatal(c.clockView)
	}
	old := c.Code
	c.sample(now, seq, 0, false, false)
	for i := 0; i < 5; i++ {
		gate(450 - i*20)
	}
	if c.Code != old || c.Writes != 1 || c.Phase != "warming" {
		t.Fatal("should hold", c.clockView)
	}
	for i := 0; i < 30; i++ {
		gate(1)
	}
	if c.Code != old || c.Phase != "stable" || c.Writes != 1 {
		t.Fatal("recovered", c.clockView)
	}
}

func TestClockDiscontinuity(t *testing.T) {
	c := mockClock(t)
	now := time.Unix(1, 0)
	c.apply(now, 2048, true)
	for i := 0; i < 50; i++ {
		now = now.Add(time.Second)
		c.sample(now, (i+i/4)&255, 30719900, true, false)
		c.persist(now)
	}
	if c.Code != 2048 || c.Writes != 0 {
		t.Fatal(c.clockView)
	}
	for i := 0; i < 50; i++ {
		now = now.Add(time.Second)
		c.sample(now, i, 30719900, true, true)
	}
	if c.Code != 2048 || c.Phase != "paused" {
		t.Fatal(c.clockView)
	}
	for i := 0; i < 50; i++ {
		now = now.Add(time.Second)
		c.sample(now, 50+i, 30719900, true, false)
	}
	if !c.failed || c.Phase != "response" || c.Writes != 0 {
		t.Fatal("no response", c.clockView)
	}
}
func TestClockAPI(t *testing.T) {
	c := mockClock(t)
	s := &State{pl: &hardware{clock: c}}
	for _, q := range []string{"{}", `{"auto":false}`, `{"auto":true,"code":1}`, `{"auto":false,"code":4096}`, `{"auto":false,"code":-1}`, `{"auto":false,"code":100,"offset":0}`} {
		w := httptest.NewRecorder()
		s.clockAPI(w, httptest.NewRequest("POST", "/api/clock", strings.NewReader(q)))
		if w.Code != 400 {
			t.Fatal(q, w.Code)
		}
	}
	w := httptest.NewRecorder()
	s.clockAPI(w, httptest.NewRequest("POST", "/api/clock", strings.NewReader(`{"auto":false,"code":0}`)))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"saved_auto":false`) || !strings.Contains(w.Body.String(), `"code":0`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestCarrierTrimEpoch(t *testing.T) {
	var m liveMinute
	for i := 0; i < 2*mpxRate; i++ {
		m.add(2159, 78000)
	}
	m.restartOffset()
	for i := 0; i < 2*mpxRate; i++ {
		m.add(-13, 0)
	}
	if m.display.Seconds != 4 || m.display.OffsetSeconds != 1 || m.display.OffsetHz != -13 || m.display.Over != 2*mpxRate {
		t.Fatal(m.display)
	}
}
