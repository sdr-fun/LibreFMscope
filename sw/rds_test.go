package main

import (
	"math"
	"strings"
	"testing"
)

func makeRDSBlock(data uint16, offset uint32) uint32 {
	w := uint32(data) << 10
	return w | (rdsRemainder(w) ^ offset)
}
func makeRDSBits(group [4]uint16) []bool {
	offsets := [4]uint32{rdsOffsetA, rdsOffsetB, rdsOffsetC, rdsOffsetD}
	if group[1]&(1<<11) != 0 {
		offsets[2] = rdsOffsetCP
	}
	bits := make([]bool, 0, 104)
	for b, w := range group {
		code := makeRDSBlock(w, offsets[b])
		for k := 25; k >= 0; k-- {
			bits = append(bits, code&(1<<uint(k)) != 0)
		}
	}
	return bits
}
func psRDSGroup(seg int) [4]uint16 {
	ps := "EUROPA+ "
	return [4]uint16{0xE123, 1<<10 | 10<<5 | uint16(seg), 0x0102, uint16(ps[seg*2])<<8 | uint16(ps[seg*2+1])}
}
func TestRDSCRCAndParser(t *testing.T) {
	decoder := NewRDSDecoder(256000)
	for seg := 0; seg < 4; seg++ {
		g := psRDSGroup(seg)
		for i, b := range g {
			ofs := []uint32{rdsOffsetA, rdsOffsetB, rdsOffsetC, rdsOffsetD}[i]
			cw := makeRDSBlock(b, ofs)
			if !rdsValid(cw, ofs) {
				t.Fatalf("CRC offset %d", i)
			}
			if rdsValid(cw^(1<<9), ofs) {
				t.Fatalf("corrupt CRC accepted")
			}
		}
		decoder.parseGroup(g)
	}
	s := decoder.Snapshot()
	if s.PI != "E123" || s.PS != "EUROPA+" || s.PTY != 10 || len(s.AF) != 2 {
		t.Fatalf("wrong PS/PI/AF: %+v", s)
	}
	text := "HELLO FM MONITOR"
	text += strings.Repeat(" ", 64-len(text))
	for seg := 0; seg < 16; seg++ {
		pos := seg * 4
		decoder.parseGroup([4]uint16{0xE123, 2<<12 | uint16(seg), uint16(text[pos])<<8 | uint16(text[pos+1]), uint16(text[pos+2])<<8 | uint16(text[pos+3])})
	}
	if decoder.Snapshot().RadioText != "HELLO FM MONITOR" {
		t.Fatalf("RT: %q", decoder.Snapshot().RadioText)
	}
}
func TestRDSBlockSync(t *testing.T) {
	h := rdsHyp{}
	rawState := false
	syncCount := 0
	for cycle := 0; cycle < 8; cycle++ {
		for seg := 0; seg < 4; seg++ {
			bits := makeRDSBits(psRDSGroup(seg))
			for _, b := range bits {
				// actual transmitted symbol is differentially encoded.
				// We generate a marker state here and feed it as the raw symbol.
				if b {
					rawState = !rawState
				}
				g, ok := h.feedSymbol(rawState)
				if ok && g[0] != 0xE123 {
					t.Fatalf("unexpected PI %04X", g[0])
				}
				if ok {
					syncCount++
				}
			}
		}
	}
	if syncCount < 10 {
		t.Fatalf("only %d group(s) found", syncCount)
	}
}

func TestRDSPhysicalLayer(t *testing.T) {
	// Full MPX 19 kHz pilot + 57 kHz DSB-SC Manchester/RDS.
	// All group CRC words are generated independently of the PHY.
	bits := make([]bool, 0)
	for cycle := 0; cycle < 12; cycle++ {
		for seg := 0; seg < 4; seg++ {
			bits = append(bits, makeRDSBits(psRDSGroup(seg))...)
		}
	}
	transmitted := make([]float64, len(bits))
	state := false
	for i, b := range bits {
		if b {
			state = !state
		}
		if state {
			transmitted[i] = 1
		} else {
			transmitted[i] = -1
		}
	}
	const fs = 256000.0
	p := NewStereoDSP(fs)
	for j := 0; j < int(3.3*fs); j++ {
		sec := float64(j) / fs
		position := sec * rdsBaud
		bit := int(position)
		if bit >= len(transmitted) {
			break
		}
		halfSign := 1.0
		if position-float64(bit) >= .5 {
			halfSign = -1
		}
		mpx := 6750*math.Cos(2*math.Pi*19000*sec) + 2500*transmitted[bit]*halfSign*math.Cos(2*math.Pi*57000*sec+.47)
		p.Feed(mpx)
	}
	s := p.rdsDecoder.Snapshot()
	if s.GoodGroups < 8 || s.PS != "EUROPA+" {
		t.Fatalf("full RDS PHY did not lock: %+v", s)
	}
	t.Logf("RDS PHY: %d valid, %d invalid, PI=%s PS=%s", s.GoodGroups, s.FailedGroups, s.PI, s.PS)
}

func TestRDSPhysicalNoisyOffset(t *testing.T) {
	bits := make([]bool, 0)
	for cycle := 0; cycle < 16; cycle++ {
		for seg := 0; seg < 4; seg++ {
			bits = append(bits, makeRDSBits(psRDSGroup(seg))...)
		}
	}
	levels := make([]float64, len(bits))
	state := false
	for j, bit := range bits {
		if bit {
			state = !state
		}
		if state {
			levels[j] = 1
		} else {
			levels[j] = -1
		}
	}
	p := NewStereoDSP(256000)
	noise := uint32(0x7af11d1)
	for j := 0; j < int(3.5*256000); j++ {
		x := float64(j) / 256000
		index := int(x * rdsBaud)
		if index >= len(levels) {
			break
		}
		half := 1.0
		if x*rdsBaud-float64(index) >= .5 {
			half = -1
		}
		// A 0.4 Hz pilot clock offset, 1.1 rad phase offset, audio and noise.
		pilotPhase := 2*math.Pi*19000.4*x + .39
		noise = 1664525*noise + 1013904223
		rand := float64(noise>>16)/65535 - .5
		mpx := 8000*math.Sin(2*math.Pi*1100*x) + 6750*math.Cos(pilotPhase) + 2400*levels[index]*half*math.Cos(3*pilotPhase+1.1) + 700*rand
		p.Feed(mpx)
	}
	s := p.rdsDecoder.Snapshot()
	if s.GoodGroups < 10 || s.PS != "EUROPA+" {
		t.Fatalf("noisy-offset PHY: %+v", s)
	}
	t.Logf("noisy RDS: groups=%d failed=%d, PS=%q", s.GoodGroups, s.FailedGroups, s.PS)
}
