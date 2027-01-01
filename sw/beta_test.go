package main

import (
	"bytes"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMinutePower(t *testing.T) {
	var m liveMinute
	for n := 0; n < 61*mpxRate; n++ {
		x := 19000 / math.Sqrt2
		if n == 0 {
			x = 75000
		}
		if n == 1 {
			x = -75001
		}
		m.add(x+2159.375, x)
		if n == 60*mpxRate-1 && (m.display.Seconds != 60 || m.display.Over != 1 || math.Abs(m.display.Power) > .01) {
			t.Fatal(m.display)
		}
	}
	if m.display.Seconds != 60 || m.display.Over != 0 || m.display.Power != 0 || math.Abs(m.display.OffsetHz-2159.375-19000/math.Sqrt2+(1+38000/math.Sqrt2)/(61*mpxRate)) > .001 {
		t.Fatal(m.display)
	}
}
func TestInstrument(t *testing.T) {
	p := &hardware{mem: make([]byte, 128)}
	if p.diagnostics() != nil {
		t.Fatal("old FPGA")
	}
	p.set(40, 0x464d0201)
	p.set(44, 8)
	p.set(48, (20480<<16)+19200)
	p.set(52, 1)
	p.set(56, 2)
	p.set(60, 3)
	p.set(64, 30720003)
	p.set(68, 30719998)
	m := p.diagnostics()
	if m.Peak != [2]float64{75, 80} || m.Window != 8 || m.Over != [2]uint32{1, 2} || *m.Ref < .09 || *m.PPS > -.06 || m.Trim != nil {
		t.Fatal(m)
	}
	if m.RefLED != nil {
		t.Fatal("D10 reported on a previous FPGA image")
	}
	p.set(76, 0x4c454431)
	p.set(64, 30800000)
	if led := p.diagnostics(); led.RefLED == nil || !*led.RefLED || led.Ref != nil {
		t.Fatal("10 MHz present outside the sample rate check", led)
	}
	p.set(60, 2)
	if led := p.diagnostics(); led.RefLED == nil || *led.RefLED || led.PPS == nil {
		t.Fatal("PPS must not light D10", led)
	}
	p.set(60, 0)
	if p.diagnostics().Ref != nil {
		t.Fatal("stale reference")
	}
}
func TestReportHistory(t *testing.T) {
	dir := t.TempDir()
	h := &reportStore{}
	h.open(dir)
	a := &survey{id: "1798740000000-1", start: time.Unix(1798740000, 0), freq: 104.4, duration: 60, frames: 1875, samples: 60 * mpxRate, trace: make([]secondStat, 60), demo: true, station: "FM", profile: "mono"}
	a.program.seconds = 60
	if err := h.save(a); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "FM-1798740000004-2.zip"), []byte("interrupted"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "user.zip"), []byte("local"), 0600); err != nil {
		t.Fatal(err)
	}
	var h2 reportStore
	h2.open(dir)
	if len(h2.records) != 1 || *h2.records[0].Score != 10 || h2.records[0].Balance != nil {
		t.Fatal(h2.records)
	}
	for _, lang := range []string{"ru", "en"} {
		w := httptest.NewRecorder()
		h2.pdf(w, httptest.NewRequest("GET", "/api/reports/pdf?id="+a.id+"&lang="+lang, nil))
		if w.Code != 200 || !bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF-")) {
			t.Fatal(w.Code)
		}
	}
	// Keep arbitrary files, do not rotate incomplete jobs into the index.
	if _, e := os.Stat(filepath.Join(dir, "user.zip")); e != nil {
		t.Fatal(e)
	}
}

func TestCarrierOffsetAndGates(t *testing.T) {
	var m liveMinute
	for n := 0; n < mpxRate*(carrierWindow+1); n++ {
		ac := float64(7000)
		if n%2 == 0 {
			ac = -ac
		}
		delta := -2159.375
		if n < mpxRate {
			delta = 115.25
		}
		m.add(delta+ac, ac)
		if n == mpxRate-1 && m.display.OffsetHz != 115.25 {
			t.Fatal(m.display)
		}
	}
	if m.display.OffsetHz != -2159.375 || m.display.Over != 0 {
		t.Fatal(m.display)
	}
	var h referenceHistory
	ref := 2.0
	for j := 0; j < carrierWindow; j++ {
		for poll := 0; poll < 31; poll++ {
			r := &PLReading{Ref: &ref, refSeq: uint8(240 + j)}
			window := m.display
			window.Seconds = window.OffsetSeconds
			h.observe(r, window, 104.4)
			if r.RefWindows != j+1 || (j < carrierWindow-1) != (r.EstimatedHz == nil) {
				t.Fatal(j, poll, r)
			}
			if j == carrierWindow-1 && math.Abs(*r.EstimatedHz-(-2159.375+104.397840625*2)) > 1e-6 {
				t.Fatal(*r.EstimatedHz)
			}
		}
	}
	r := &PLReading{Ref: &ref, refSeq: h.seq + 2}
	window := m.display
	window.Seconds = window.OffsetSeconds
	h.observe(r, window, 104.4)
	if r.EstimatedHz != nil || r.RefWindows != 1 {
		t.Fatal(r)
	}
	h.observe(&PLReading{}, m.display, 104.4)
	if h.count != 0 {
		t.Fatal("reference loss")
	}
	ref = -1.25
	for j := 0; j < 10; j++ {
		r = &PLReading{Ref: &ref, refSeq: uint8(j)}
		h.observe(r, MinuteReading{Seconds: j + 1, OffsetHz: 125}, 100)
		if (j < 9) != (r.EstimatedHz == nil) {
			t.Fatal(j, r)
		}
	}
	if math.Abs(*r.EstimatedHz) > .001 {
		t.Fatal(*r.EstimatedHz)
	}
	ref = 3
	r = &PLReading{Ref: &ref, refSeq: 10}
	h.observe(r, m.display, 100)
	if r.EstimatedHz != nil || r.RefWindows != 1 {
		t.Fatal("reference jump", r)
	}
}
