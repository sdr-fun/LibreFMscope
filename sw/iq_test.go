package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"testing"
	"time"
)

// Replay words from iq_mpx.cpp through the unmodified board-side DSP and scoring.
// Use one second of pre-roll. File RF levels / contrast use the independently
// measured average spectrum, since AXI spectrum buffers are not in the WAV.
func TestIQReplay(t *testing.T) {
	base := os.Getenv("IQ_DIR")
	if base == "" {
		t.Skip("Set IQ_DIR to the directory containing the extracted station")
	}
	read := func(s string) []byte {
		b, e := os.ReadFile(base + "/" + s)
		if e != nil {
			t.Fatal(e)
		}
		return b
	}
	raw := read("96900000.mpx")
	if len(raw) < 61*mpxRate*4 {
		t.Fatal(len(raw))
	}
	var source struct {
		Fs    int
		Rails uint64
	}
	var profiles map[string]struct {
		RF, MPX, Peak float64
		Over75        int64
	}
	if e := json.Unmarshal(read("source.json"), &source); e != nil {
		t.Fatal(e)
	}
	if e := json.Unmarshal(read("independent.json"), &profiles); e != nil {
		t.Fatal(e)
	}
	ref, ok := profiles["96900000_scope"]
	if !ok || source.Fs != 25000000 || ref.RF >= 0 {
		t.Fatal("Missing or invalid RF reference")
	}
	bins := read("96900000.bins")
	if len(bins) != 768*8 {
		t.Fatal(len(bins))
	}
	rf := make([]float64, 768)
	for i := range rf {
		rf[i] = math.Float64frombits(binary.LittleEndian.Uint64(bins[i*8:]))
	}
	var words [8192]uint32
	s := &State{sampleRate: mpxRate, pl: &hardware{}}
	d := s.processor()
	now := time.Date(2026, 5, 9, 16, 43, 16, 0, time.UTC)
	a := &survey{freq: 96.9, site: "IQ replay", start: now, duration: 60, fileRate: source.Fs, fileStart: 1, clips: source.Rails, rfHigh: -140, peakL: -140, peakR: -140, pilotLow: 200}
	n := 0
	for n < 61*mpxRate {
		end := min(n+len(words), 61*mpxRate)
		if n < mpxRate {
			end = min(end, mpxRate)
		}
		if n == mpxRate {
			a.lastRDS = d.latest.RDS
			d.audit = a
			d.stereo.meter = a
		}
		for k := n; k < end; k++ {
			words[k-n] = binary.LittleEndian.Uint32(raw[4*k:])
		}
		d.block(words[:end-n])
		d.stereo.TakePCM()
		d.hwRF = rf
		d.hwMPX = make([]float64, 300)
		d.rfPower = energy(ref.RF) * 2048 * 2048
		d.rfCount = 1
		d.frame(now.Add(time.Duration(end) * time.Second / mpxRate))
		if n >= mpxRate {
			a.frame(d.latest)
		}
		n = end
	}
	if a.samples != 60*mpxRate || a.program.seconds != 60 {
		t.Fatal(a.samples, a.program.seconds)
	}
	q := a.assess()
	if a.lastRDS.PI != "6203" || a.lastRDS.PS != "YLESUOMI" || a.good < 675 ||
		q.Grade != "7.5 / 10" || q.Advisory == "" || math.Abs(a.maxPower()-ref.MPX) > .01 ||
		math.Abs(float64(a.over-ref.Over75)) > 50 || math.Abs(math.Max(-a.low, a.high)/1e3-ref.Peak) > 5 {
		t.Errorf("Unexpected result for the reference recording: %v", q)
	}
	values := map[string]any{"profile": q.Profile, "score": q.Grade, "criteria": q.Rows, "maximum": math.Max(-a.low, a.high) / 1e3, "rms": math.Sqrt(a.squares/float64(a.samples)) / 1e3, "mpx": a.maxPower(), "samples": a.samples, "over75": a.over, "near_limit": a.nearLimit, "pilot_khz": a.pilot / float64(a.pilotFrames), "pilot_hz": 19000 + a.phaseSum/float64(a.phaseN), "balance": level(a.lpower / a.rpower), "PS": a.lastRDS.PS, "PI": a.lastRDS.PI, "crc_good": a.good, "crc_bad": a.bad, "pilot_low": a.pilotLow, "pilot_high": a.pilotHigh, "pilot_frames": a.pilotFrames, "frame_count": a.frames}
	values["RadioText"] = a.lastRDS.RadioText
	values["warning"] = q.Advisory
	j, e := json.MarshalIndent(values, "", "  ")
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(base+"/replay.json", j, 0600); e != nil {
		t.Fatal(e)
	}
	fmt.Println(string(j))
	if dst := os.Getenv("IQ_PDF"); dst != "" {
		for _, lang := range []language{ru, en} {
			pdf, err := a.renderLang(lang)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(dst+"_"+lang.code()+".pdf", pdf, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
