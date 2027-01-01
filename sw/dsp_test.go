package main

import (
	"encoding/binary"
	"math"
	"testing"
	"time"
)

func TestFFTBin(t *testing.T) {
	re := make([]float64, fftN)
	im := make([]float64, fftN)
	for i := range re {
		re[i] = math.Cos(2 * math.Pi * float64(47*i) / fftN)
	}
	fft(re, im)
	if math.Abs(math.Hypot(re[47], im[47])-fftN/2) > 1e-5 {
		t.Fatalf("unexpected FFT magnitude %v", math.Hypot(re[47], im[47]))
	}
}
func TestSyntheticFM(t *testing.T) {
	fs := 240000.0
	d := NewDSP(fs)
	var phase, tSec float64
	raw := make([]byte, 4096*4)
	for block := 0; block < 65; block++ {
		for j := 0; j < 4096; j++ {
			deviation := 33000*math.Sin(2*math.Pi*1100*tSec) + 6750*math.Sin(2*math.Pi*19000*tSec)
			phase += 2 * math.Pi * deviation / fs
			binary.LittleEndian.PutUint16(raw[j*4:], uint16(int16(1200*math.Cos(phase))))
			binary.LittleEndian.PutUint16(raw[j*4+2:], uint16(int16(1200*math.Sin(phase))))
			tSec += 1 / fs
		}
		d.Process(raw)
	}
	// Tests process data deterministically but frame() runs on wall-clock time.
	d.mu.Lock()
	if d.totalDev > 0 {
		d.frame(d.lastTime.Add(1e9))
	} // Process may already have published this block.
	d.mu.Unlock()
	m := d.Snapshot()
	if m.DeviationRMS < 18 || m.DeviationRMS > 29 {
		t.Fatalf("deviation rms wrong: %.3f", m.DeviationRMS)
	}
	if m.PilotPercent < 6 || m.PilotPercent > 12 {
		t.Fatalf("pilot wrong: %.3f", m.PilotPercent)
	}
	if len(m.RFSpectrum) != 512 || len(m.MPXSpectrum) != 300 {
		t.Fatal("unexpected FFT shape")
	}
}

// The pilot detector should not depend on FFT-bin alignment or pilot phase.
// A digital 19-kHz FM pilot with 6750 Hz peak deviation is 9% of 75 kHz.
func TestPilotDDSStability(t *testing.T) {
	const fs = 2100000.0
	d := NewDSP(fs)
	const nSamples = 2100000 * 2
	const chunk = 8192
	raw := make([]byte, chunk*4)
	var phase float64
	readings := []float64{}
	for start := 0; start < nSamples; start += chunk {
		count := chunk
		if nSamples-start < count {
			count = nSamples - start
		}
		for j := 0; j < count; j++ {
			tm := float64(start+j) / fs
			deviation := 33000*math.Sin(2*math.Pi*1700*tm) + 6750*math.Sin(2*math.Pi*19000*tm+0.63)
			phase += 2 * math.Pi * deviation / fs
			binary.LittleEndian.PutUint16(raw[j*4:], uint16(int16(1300*math.Cos(phase))))
			binary.LittleEndian.PutUint16(raw[j*4+2:], uint16(int16(1300*math.Sin(phase))))
		}
		d.Process(raw[:count*4])
		if start > fs && (start/chunk)%20 == 0 {
			d.mu.Lock()
			if d.totalDev > 0 {
				d.frame(d.lastTime.Add(2e9))
			} // Process may already have published this block.
			d.mu.Unlock()
			readings = append(readings, d.Snapshot().PilotPercent)
		}
	}
	d.mu.Lock()
	if d.totalDev > 0 {
		d.frame(d.lastTime.Add(2e9))
	} // Process may already have published this block.
	d.mu.Unlock()
	pilot := d.Snapshot().PilotPercent
	t.Logf("pilot 9%% DDS measured: %.4f%%; sampled: %v", pilot, readings)
	if pilot < 8.65 || pilot > 9.35 {
		t.Fatalf("pilot estimator inaccurate: %.4f", pilot)
	}
	for _, v := range readings {
		if math.Abs(v-pilot) > 0.25 {
			t.Fatalf("pilot unstable (%.4f vs %.4f)", v, pilot)
		}
	}
}

func TestPilotAtNarrowFIRRate(t *testing.T) {
	// The DUT FIR itself is external hardware; here we check the DSP after
	// receiving decimated IQ at the intended output rate.
	const fs = 768000.0
	const nSamples = 768000
	d := NewDSP(fs)
	if d.rfDecim != 1 {
		t.Fatalf("expected full-rate RF spectrum at 768k, got %d", d.rfDecim)
	}
	raw := make([]byte, 4096*4)
	var phase float64
	for start := 0; start < nSamples; start += 4096 {
		count := 4096
		if start+count > nSamples {
			count = nSamples - start
		}
		for k := 0; k < count; k++ {
			tm := float64(start+k) / fs
			dev := 32500*math.Sin(2*math.Pi*1450*tm) + 6750*math.Sin(2*math.Pi*19000*tm+0.3)
			phase += 2 * math.Pi * dev / fs
			binary.LittleEndian.PutUint16(raw[4*k:], uint16(int16(1300*math.Cos(phase))))
			binary.LittleEndian.PutUint16(raw[4*k+2:], uint16(int16(1300*math.Sin(phase))))
		}
		d.Process(raw[:count*4])
	}
	d.mu.Lock()
	if d.totalDev > 0 {
		d.frame(d.lastTime.Add(time.Second))
	} // Process may already have published this block.
	d.mu.Unlock()
	pilot := d.Snapshot().PilotPercent
	t.Logf("narrow-mode FM pilot %.2f%%", pilot)
	if pilot < 8.6 || pilot > 9.4 {
		t.Fatalf("pilot %.3f%% outside tolerance", pilot)
	}
}
