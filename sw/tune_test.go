package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHotTunePreservesCaptureWorker(t *testing.T) {
	s := &State{center: 104.4, sampleRate: 240000, demo: true, dsp: NewDSP(240000), audio: NewAudioHub(), stationRecords: map[int]*StationRecord{}}
	c := &Controller{state: s}
	c.start()
	defer c.stop()
	originalDone := c.done
	started := time.Now()
	if err := c.tune(102.7); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("demo tune took %s", elapsed)
	}
	if c.done != originalDone {
		t.Fatal("tune unexpectedly restarted the capture worker")
	}
	s.mu.RLock()
	got, epoch := s.center, s.tuneEpoch
	s.mu.RUnlock()
	if got != 102.7 || epoch != 1 {
		t.Fatalf("center %v, epoch %v", got, epoch)
	}
	if err := c.tune(99.9); err != nil {
		t.Fatal(err)
	}
	if c.done != originalDone {
		t.Fatal("second tune restarted capture worker")
	}
}

func TestHotTuneRFAttributeAndNoCaptureRestart(t *testing.T) {
	phy := t.TempDir()
	lo := filepath.Join(phy, rxLOAttr)
	if err := os.WriteFile(lo, []byte("104400000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s := &State{phy: phy, center: 104.4, sampleRate: narrowFS, dsp: NewDSP(narrowFS), audio: NewAudioHub(), stationRecords: map[int]*StationRecord{}}
	// A present cancelFunc stands for an active capture: the tuner must not
	// stop it or use a new child process. (No hardware in CI.)
	done := make(chan struct{})
	c := &Controller{state: s, cancel: func() { t.Error("capture was cancelled") }, done: done}
	defer func() { c.cancel = nil; c.done = nil }()
	if err := c.tune(103.2); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(lo)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != "103200000\n" {
		t.Fatalf("bad LO attribute %q", b)
	}
	if s.settleSamples < 100000 || s.tuneEpoch != 1 || s.center != 103.2 {
		t.Fatalf("wrong state %+v", s)
	}
}

func TestTuneRejectsInvalidFrequencies(t *testing.T) {
	s := &State{center: 104.4, demo: true, stationRecords: map[int]*StationRecord{}}
	c := &Controller{state: s}
	for _, v := range []float64{87, 108.1} {
		if c.tune(v) == nil {
			t.Errorf("accepted %v", v)
		}
	}
}
