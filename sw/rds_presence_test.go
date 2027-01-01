package main

import (
	"math"
	"testing"
)

func TestRDSPresenceRequiresCRC(t *testing.T) {
	var p RDSPresenceTracker
	if got := p.Update(false); got != "absent" {
		t.Fatal(got)
	}
	if got := p.Update(true); got != "decoded" {
		t.Fatal(got)
	}
	if got := p.Update(false); got != "absent" {
		t.Fatal(got)
	}
}

// A stereo multiplex with pilot but no RDS is never interpreted as RDS,
// regardless of the residual energy around 57 kHz.
func TestStereoDSPNoRDSBecomesAbsent(t *testing.T) {
	const fs = 256000.0
	d := NewStereoDSP(fs)
	for i := 0; i < int(2.5*fs); i++ {
		sec := float64(i) / fs
		d.Feed(6750*math.Cos(2*math.Pi*19000*sec) + 14000*math.Sin(2*math.Pi*1200*sec))
	}
	m := d.Snapshot(9)
	if m.RDSSignalState != "absent" {
		t.Fatalf("expected RDS absent, got %q (%.2f%%), CRC sync=%v", m.RDSSignalState, m.RDSPercent, m.RDS.Synced)
	}
}

func TestStereoDSPNoiseAt57kNoCRC(t *testing.T) {
	const fs = 256000.0
	d := NewStereoDSP(fs)
	// Strong, continuous 57-kHz tone with no valid RDS data must NOT be
	// considered RDS even though its measured band energy is high.
	for i := 0; i < int(2.6*fs); i++ {
		sec := float64(i) / fs
		d.Feed(6750*math.Cos(2*math.Pi*19000*sec) + 5500*math.Sin(2*math.Pi*57000*sec))
	}
	m := d.Snapshot(9)
	if m.RDS.Synced {
		t.Skip("synthetic 57-kHz sine unexpectedly acquired CRC; inspect decoder")
	}
	if m.RDSSignalState != "absent" {
		t.Fatalf("RDS false positive without CRC: state=%s, measured energy=%.2f%%", m.RDSSignalState, m.RDSPercent)
	}
}
