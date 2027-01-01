package main

import (
	"math"
	"testing"
)

// A fixed-amplitude, differentially and biphase-coded RDS transmitter.
// The signal's symbol pattern changes, but its configured deviation does not.
func TestRDSLevelStableWithProgramAudio(t *testing.T) {
	const fs = 256000.0
	p := NewStereoDSP(fs)
	symbols := demoRDSLevels()
	readings := []float64{}
	oldReadings := []float64{}
	for j := 0; j < int(5*fs); j++ {
		ts := float64(j) / fs
		symbolPos := ts * rdsBaud
		coded := symbols[int(symbolPos)%len(symbols)]
		if symbolPos-math.Floor(symbolPos) >= .5 {
			coded = -coded
		}
		mpx := 6750*math.Cos(2*math.Pi*19000*ts) +
			2500*coded*math.Cos(2*math.Pi*57000*ts+.4) +
			23000*(.25+.75*math.Pow(math.Sin(2*math.Pi*.7*ts), 2))*math.Sin(2*math.Pi*15000*ts)*math.Cos(2*math.Pi*38000*ts)
		p.Feed(mpx)
		if (j+1)%int(fs/5) == 0 && ts >= 2.0 {
			readings = append(readings, p.rdsMeter.Percent())
			oldReadings = append(oldReadings, 100*2*math.Sqrt(math.Max(0, p.rdsMeanPower))/75000)
		}
	}
	lo, hi := 100.0, 0.0
	oldlo, oldhi := 100.0, 0.0
	for k, v := range readings {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
		o := oldReadings[k]
		if o < oldlo {
			oldlo = o
		}
		if o > oldhi {
			oldhi = o
		}
	}
	t.Logf("new RDS level min=%.3f%% max=%.3f%% range=%.3f pp; old min=%.3f%% max=%.3f%% range=%.3f pp", lo, hi, hi-lo, oldlo, oldhi, oldhi-oldlo)
	if hi-lo > .30 {
		t.Fatalf("RDS level not stable: range %.3f percentage points", hi-lo)
	}
	if lo < 0.8 {
		t.Fatalf("RDS lost in 15-kHz stereo audio: %.3f", lo)
	}
	snap := p.rdsDecoder.Snapshot()
	if snap.GoodGroups < 12 {
		t.Fatalf("RDS decoder regressed: %+v", snap)
	}
}

func TestRDSLevelRejectsAdjacentStereoSideband(t *testing.T) {
	const fs = 256000.0
	p := NewStereoDSP(fs)
	for j := 0; j < int(2.2*fs); j++ {
		ts := float64(j) / fs
		mpx := 6750*math.Cos(2*math.Pi*19000*ts) + 23000*math.Sin(2*math.Pi*15000*ts)*math.Cos(2*math.Pi*38000*ts)
		p.Feed(mpx)
	}
	level := p.rdsMeter.Percent()
	t.Logf("15-kHz L-R audio, RDS TX off: RDS meter %.4f%%", level)
	if level > .20 {
		t.Fatalf("RDS meter includes high-frequency stereo components: %.4f%%", level)
	}
}
