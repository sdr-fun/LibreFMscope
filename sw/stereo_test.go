package main

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func runStereoSignal(t *testing.T, kind string, phaseDeg float64) Measurements {
	t.Helper()
	const fs = 768000.0
	d := NewDSP(fs)
	raw := make([]byte, 4096*4)
	phase, tSec := 0.0, 0.0
	for k := 0; k < 140; k++ {
		for j := 0; j < 4096; j++ {
			audio := 15000 * math.Sin(2*math.Pi*1000*tSec)
			pilotPhi := .4
			pilot := 6750 * math.Cos(2*math.Pi*19000*tSec+pilotPhi)
			// ITU-R BS.450: 38-kHz carrier in quadrature to doubled 19-kHz pilot.
			// With pilot cos(theta), S = -sin(2theta) at positive L-R.
			stereo := 0.0
			if kind == "left" {
				stereo = -audio * math.Sin(2*(2*math.Pi*19000*tSec+pilotPhi))
			}
			if kind == "right" {
				stereo = audio * math.Sin(2*(2*math.Pi*19000*tSec+pilotPhi))
			}
			rds := 2200 * math.Cos(2*math.Pi*57000*tSec+3*pilotPhi+phaseDeg*math.Pi/180)
			v := audio + stereo + pilot + rds
			phase += 2 * math.Pi * v / fs
			i, q := int16(1600*math.Cos(phase)), int16(1600*math.Sin(phase))
			binary.LittleEndian.PutUint16(raw[4*j:], uint16(i))
			binary.LittleEndian.PutUint16(raw[4*j+2:], uint16(q))
			tSec += 1 / fs
		}
		d.Process(raw)
	}
	d.mu.Lock()
	if d.totalDev > 0 {
		d.frame(d.lastTime.Add(1e9))
	} // Process may already have published this block.
	d.mu.Unlock()
	return d.Snapshot()
}
func TestStereoDemodLOnly(t *testing.T) {
	m := runStereoSignal(t, "left", 20)
	t.Logf("pilot %.2f L %.2f R %.2f balance %.2f correlation %.3f RDS %.2f phase %.2f", m.PilotPercent, m.LeftRMSPercent, m.RightRMSPercent, m.StereoBalanceDB, m.StereoCorrelation, m.RDSSubcarrierPercent, *m.RDSPhaseDeg)
	if m.LeftRMSPercent < 8 || m.RightRMSPercent > 2 {
		t.Fatalf("Left-only stereo demod failed L %.2f R %.2f", m.LeftRMSPercent, m.RightRMSPercent)
	}
	if !m.StereoPresent {
		t.Fatal("pilot did not trigger stereo")
	}
	if m.RDSPhaseDeg == nil {
		t.Fatal("synthetic RDS phase estimator was not ready")
	}
}
func TestStereoDemodROnly(t *testing.T) {
	m := runStereoSignal(t, "right", -25)
	t.Logf("L %.2f R %.2f corr %.3f phase %v", m.LeftRMSPercent, m.RightRMSPercent, m.StereoCorrelation, m.RDSPhaseDeg)
	if m.RightRMSPercent < 8 || m.LeftRMSPercent > 2 {
		t.Fatalf("Right-only demod failed L %.2f R %.2f", m.LeftRMSPercent, m.RightRMSPercent)
	}
}
func TestStationHistoryRoundtrip(t *testing.T) {
	s := &State{stationRecords: make(map[int]*StationRecord), historyPath: filepath.Join(t.TempDir(), "hist.json")}
	s.recordMeasurements(101.4, Measurements{FrameSeq: 1, RateMSPS: .768, Updated: "2026-11-23T03:00:00Z", DigitalPower: -30, PilotPercent: 9, DeviationPeak: 70, MPXSpectrum: make([]float64, 300)})
	s.recordMeasurements(101.4, Measurements{FrameSeq: 2, RateMSPS: .768, Updated: "2026-11-23T03:00:01Z", DigitalPower: -32, PilotPercent: 8.8, DeviationPeak: 72, MPXSpectrum: make([]float64, 300)})
	if err := s.saveStationHistory(); err != nil {
		t.Fatal(err)
	}
	s2 := &State{stationRecords: make(map[int]*StationRecord), historyPath: s.historyPath}
	if err := s2.loadStationHistory(); err != nil {
		t.Fatal(err)
	}
	recs := s2.stationList()
	if len(recs) != 1 || recs[0].Frames != 2 || math.Abs(recs[0].PilotMin-8.8) > .01 {
		t.Fatalf("saved history invalid: %#v", recs)
	}
	if _, err := os.Stat(s.historyPath); err != nil {
		t.Fatal(err)
	}
}
func TestStationPeakSelection(t *testing.T) {
	p := make([]ScanPoint, 206)
	for i := range p {
		p[i] = ScanPoint{Freq: 87.5 + float64(i)*.1, Level: -85}
	}
	p[60].Level = -30
	p[63].Level = -37
	p[134].Level = -35
	stations := stationCandidatesGo(p, 48)
	if len(stations) != 3 {
		t.Fatalf("expected 3 peaks, got %#v", stations)
	}
}

func TestAudioDBFSReference(t *testing.T) {
	if got := audioDBFS(75000); math.Abs(got) > 0.01 {
		t.Fatalf("75k peak got %.2f", got)
	}
	if got := audioDBFS(75000 / math.Sqrt2); math.Abs(got+3.01) > 0.02 {
		t.Fatalf("75k sine rms %.2f", got)
	}
	if got := audioDBFS(0); got != -120 {
		t.Fatalf("silence %.2f", got)
	}
}
func TestStereoDBFSMeasurements(t *testing.T) {
	m := runStereoSignal(t, "left", 20)
	if m.AudioLeftPeakDBFS <= -30 || m.AudioLeftPeakDBFS >= 0 {
		t.Fatalf("L peak dBFS: %.2f", m.AudioLeftPeakDBFS)
	}
	if m.AudioLeftRMSDBFS > m.AudioLeftPeakDBFS {
		t.Fatalf("RMS > peak: %.2f %.2f", m.AudioLeftRMSDBFS, m.AudioLeftPeakDBFS)
	}
	if m.AudioRightRMSDBFS >= m.AudioLeftRMSDBFS-10 {
		t.Fatalf("L-only separation: L %.2f R %.2f", m.AudioLeftRMSDBFS, m.AudioRightRMSDBFS)
	}
}

// End-to-end FM I/Q -> MPX -> two-channel PCM.  This catches a regression
// where both decoded channels are accidentally sent as L+R mono.
func TestEndToEndStereoPCMChannels(t *testing.T) {
	const fs = 768000.0
	d := NewDSP(fs)
	raw := make([]byte, 4096*4)
	phase, sec := 0.0, 0.0
	var l2, r2 float64
	var samples int
	for k := 0; k < 85; k++ {
		for j := 0; j < 4096; j++ {
			pilotPhi := .6
			left := 30000 * math.Sin(2*math.Pi*970*sec)
			composite := left + -left*math.Sin(2*(2*math.Pi*19000*sec+pilotPhi)) + 6750*math.Cos(2*math.Pi*19000*sec+pilotPhi)
			phase += 2 * math.Pi * composite / fs
			i, q := int16(1300*math.Cos(phase)), int16(1300*math.Sin(phase))
			binary.LittleEndian.PutUint16(raw[j*4:], uint16(i))
			binary.LittleEndian.PutUint16(raw[j*4+2:], uint16(q))
			sec += 1 / fs
		}
		d.Process(raw)
		pcm := d.TakeAudio()
		// Ignore initial FIR / pilot lock settling.  PCM interleaving is L,R.
		if k < 15 {
			continue
		}
		for j := 0; j+3 < len(pcm); j += 4 {
			l := float64(int16(binary.LittleEndian.Uint16(pcm[j:])))
			r := float64(int16(binary.LittleEndian.Uint16(pcm[j+2:])))
			l2 += l * l
			r2 += r * r
			samples++
		}
	}
	if samples < 5000 {
		t.Fatalf("not enough PCM frames %d", samples)
	}
	separation := 10 * math.Log10(l2/math.Max(1, r2))
	t.Logf("decoded PCM L/R separation %.1f dB (%d stereo frames)", separation, samples)
	if separation < 17 {
		t.Fatalf("stereo decoder output suspiciously mono: %.1f dB", separation)
	}
}
