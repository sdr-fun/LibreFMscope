package main

import (
	"encoding/binary"
	"math"
	"testing"
)

func TestRDSFromFMQuadratures(t *testing.T) {
	const fs = 240000.0
	d := NewDSP(fs)
	data := make([]byte, 4096*4)
	symbols := demoRDSLevels()
	var phase, sec float64
	for run := 0; run < 234; run++ {
		for j := 0; j < 4096; j++ {
			sympos := sec * rdsBaud
			v := symbols[int(sympos)%len(symbols)]
			if sympos-math.Floor(sympos) >= .5 {
				v = -v
			}
			mod := 33000*math.Sin(2*math.Pi*1100*sec) + 6750*math.Sin(2*math.Pi*19000*sec) + 2800*v*math.Cos(2*math.Pi*57000*sec)
			phase += 2 * math.Pi * mod / fs
			binary.LittleEndian.PutUint16(data[j*4:], uint16(int16(1200*math.Cos(phase))))
			binary.LittleEndian.PutUint16(data[j*4+2:], uint16(int16(1200*math.Sin(phase))))
			sec += 1 / fs
		}
		d.Process(data)
		_ = d.TakeAudio()
	}
	s := d.stereo.rdsDecoder.Snapshot()
	t.Logf("RDS from IQ: %+v", s)
	if s.GoodGroups < 15 || s.PS != "EUROPA+" {
		t.Fatal("RDS IQ to decoded PS regression")
	}
}

func TestRDSFromDemoMPX(t *testing.T) {
	const fs = 240000.0
	p := NewStereoDSP(fs)
	symbols := demoRDSLevels()
	var sec float64
	for j := 0; j < int(4*fs); j++ {
		sympos := sec * rdsBaud
		v := symbols[int(sympos)%len(symbols)]
		if sympos-math.Floor(sympos) >= .5 {
			v = -v
		}
		mod := 33000*math.Sin(2*math.Pi*1100*sec) + 6750*math.Sin(2*math.Pi*19000*sec) + 2800*v*math.Cos(2*math.Pi*57000*sec)
		p.Feed(mod)
		sec += 1 / fs
	}
	s := p.rdsDecoder.Snapshot()
	t.Logf("direct MPX: %d good / %d failed; PS=%s", s.GoodGroups, s.FailedGroups, s.PS)
	if s.GoodGroups < 20 {
		t.Fail()
	}
}

func TestDemoRDSBitstreamDirect(t *testing.T) {
	levels := demoRDSLevels()
	h := rdsHyp{}
	ok := 0
	for _, v := range levels {
		g, good := h.feedSymbol(v > 0)
		if good {
			ok++
			t.Logf("group %d: %x", ok, g)
		}
	}
	t.Logf("count=%d length=%d", ok, len(levels))
	if ok < 10 {
		t.Fail()
	}
}

func TestRDSPhysicsVariants(t *testing.T) {
	for _, fs := range []float64{240000, 256000} {
		for _, withAudio := range []bool{false, true} {
			p := NewStereoDSP(fs)
			bits := make([]bool, 0)
			for c := 0; c < 8; c++ {
				for seg := 0; seg < 4; seg++ {
					bits = append(bits, makeRDSBits(psRDSGroup(seg))...)
				}
			}
			lev := make([]float64, len(bits))
			prior := false
			for i, b := range bits {
				if b {
					prior = !prior
				}
				if prior {
					lev[i] = 1
				} else {
					lev[i] = -1
				}
			}
			for j := 0; j < int(2.5*fs); j++ {
				sec := float64(j) / fs
				pos := sec * rdsBaud
				idx := int(pos)
				if idx >= len(lev) {
					break
				}
				v := lev[idx]
				if pos-float64(idx) >= .5 {
					v = -v
				}
				mod := 6750*math.Sin(2*math.Pi*19000*sec) + 2500*v*math.Cos(2*math.Pi*57000*sec)
				if withAudio {
					mod += 33000 * math.Sin(2*math.Pi*1100*sec)
				}
				p.Feed(mod)
			}
			s := p.rdsDecoder.Snapshot()
			t.Logf("fs=%v withAudio=%v groups=%d failed=%d PS=%q", fs, withAudio, s.GoodGroups, s.FailedGroups, s.PS)
		}
	}
}

func TestRDSIQAtHardwareFIRRate(t *testing.T) {
	const fs = 768000.0
	d := NewDSP(fs)
	raw := make([]byte, 16384*4)
	symbols := demoRDSLevels()
	var phase float64
	var sample uint64
	for iteration := 0; iteration < 110; iteration++ {
		for j := 0; j < 16384; j++ {
			sec := float64(sample) / fs
			pos := sec * rdsBaud
			value := symbols[int(pos)%len(symbols)]
			if pos-math.Floor(pos) >= .5 {
				value = -value
			}
			mod := 17000*math.Sin(2*math.Pi*1100*sec) + 6750*math.Cos(2*math.Pi*19000*sec) + 2800*value*math.Cos(2*math.Pi*57000*sec+0.5)
			phase += 2 * math.Pi * mod / fs
			binary.LittleEndian.PutUint16(raw[j*4:], uint16(int16(1200*math.Cos(phase))))
			binary.LittleEndian.PutUint16(raw[j*4+2:], uint16(int16(1200*math.Sin(phase))))
			sample++
		}
		d.Process(raw)
		_ = d.TakeAudio()
	}
	s := d.stereo.rdsDecoder.Snapshot()
	if s.GoodGroups < 12 || s.PS != "EUROPA+" || s.PI != "E123" {
		t.Fatalf("768k hardware-rate RDS: %+v", s)
	}
	t.Logf("768k rate: %d valid / %d missed", s.GoodGroups, s.FailedGroups)
}
