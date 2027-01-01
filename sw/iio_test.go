package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReceiverAttributes(t *testing.T) {
	dir := t.TempDir()
	attrs := map[string]string{rxSampleRateAttr: "1000000\n", rxBandwidthAttr: "400000", rxLOAttr: "2400000000\n"}
	for name, value := range attrs {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkReceiverAttrs(dir); err != nil {
		t.Fatal(err)
	}
	s := &State{phy: dir}
	if err := setReceiverDefaults(s, 2400000, 500000, false); err != nil {
		t.Fatal(err)
	}
	if s.sampleRate != 2400000 {
		t.Fatalf("sampleRate=%d", s.sampleRate)
	}
	bw, err := os.ReadFile(filepath.Join(dir, rxBandwidthAttr))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(bw)) != "500000" {
		t.Fatalf("bandwidth=%s", bw)
	}
	if err := os.Remove(filepath.Join(dir, rxBandwidthAttr)); err != nil {
		t.Fatal(err)
	}
	if err := checkReceiverAttrs(dir); err == nil || !strings.Contains(err.Error(), rxBandwidthAttr) {
		t.Fatalf("expected missing bandwidth error, got %v", err)
	}
}

func TestFIRLoadAndRollbackFakeSysfs(t *testing.T) {
	d := t.TempDir()
	attrs := map[string]string{
		rxSampleRateAttr: "2100000\n", rxBandwidthAttr: "500000\n", rxLOAttr: "104400000\n",
		"filter_fir_config":        "FIR Rx: 0,0 Tx: 0,0\n",
		"in_voltage_filter_fir_en": "0\n", "out_voltage_filter_fir_en": "0\n",
	}
	for k, v := range attrs {
		if e := os.WriteFile(filepath.Join(d, k), []byte(v), 0600); e != nil {
			t.Fatal(e)
		}
	}
	s := &State{phy: d}
	if e := setReceiverDefaults(s, narrowFS, defaultBW, true); e != nil {
		t.Fatal(e)
	}
	if !s.firEnabled || s.sampleRate != narrowFS || s.dsp.rfDecim != 1 {
		t.Fatalf("narrow state: %#v", s)
	}
	content, e := os.ReadFile(filepath.Join(d, "filter_fir_config"))
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(content), "RX 3 GAIN -6 DEC 4") || !strings.Contains(string(content), "TX 3 GAIN 0 INT 4") {
		t.Fatalf("FIR config not written: %s", content)
	}
	if e := rollbackWideband(d); e != nil {
		t.Fatal(e)
	}
	for k, want := range map[string]string{rxSampleRateAttr: "2100000", "in_voltage_filter_fir_en": "0", "out_voltage_filter_fir_en": "0"} {
		got, e := os.ReadFile(filepath.Join(d, k))
		if e != nil {
			t.Fatal(e)
		}
		if strings.TrimSpace(string(got)) != want {
			t.Fatalf("%s = %s want %s", k, got, want)
		}
	}
}
func TestNarrowSweepCoverage(t *testing.T) {
	touched := make(map[int]bool)
	for step := 0; step < 103; step++ {
		center := 87.6 + float64(step)*.2
		for j := -1; j <= 1; j++ {
			freq := center + float64(j)*.1
			ix := int(math.Round((freq - 87.5) * 10))
			if ix >= 0 && ix <= 205 {
				touched[ix] = true
			}
		}
	}
	for ix := 0; ix <= 205; ix++ {
		if !touched[ix] {
			t.Fatalf("sweep misses %.1f MHz", 87.5+float64(ix)/10)
		}
	}
}
