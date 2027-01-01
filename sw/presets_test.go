package main

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

func defaultStationPreset() StationPreset {
	return StationPreset{Freq: 104.4, Name: "Европа Плюс", City: "Стрежевой"}
}

func TestManualPresetsSeedEditAndPersistence(t *testing.T) {
	file := filepath.Join(t.TempDir(), "data", "presets.json")
	s := &State{stationPresets: make(map[int]StationPreset), stationRecords: make(map[int]*StationRecord), presetsPath: file}
	if err := s.loadPresets(); err != nil {
		t.Fatal(err)
	}
	if len(s.presetList()) != 0 {
		t.Fatal("New cards must not assign a local station to 104.4 MHz")
	}
	if err := s.putPreset(defaultStationPreset()); err != nil {
		t.Fatal(err)
	}
	a := s.presetList()
	if len(a) != 1 || a[0].Freq != 104.4 || a[0].Name != "Европа Плюс" || a[0].City != "Стрежевой" {
		t.Fatalf("wrong seed: %#v", a)
	}
	if err := s.putPreset(StationPreset{Freq: 92.1, Name: "Тестовая станция", City: "Стрежевой", Note: "Установка 1"}); err != nil {
		t.Fatal(err)
	}
	if err := s.putPreset(StationPreset{Freq: 92.1, Name: "Новое название"}); err != nil {
		t.Fatal(err)
	}
	if err := s.deletePreset(104.4); err != nil {
		t.Fatal(err)
	}
	s2 := &State{stationPresets: make(map[int]StationPreset), stationRecords: make(map[int]*StationRecord), presetsPath: file}
	if err := s2.loadPresets(); err != nil {
		t.Fatal(err)
	}
	list := s2.stationList()
	if len(list) != 1 || list[0].Name != "Новое название" || !list[0].Pinned || list[0].Frames != 0 {
		t.Fatalf("records merge: %#v", list)
	}
	if err := s2.deletePreset(92.1); err != nil {
		t.Fatal(err)
	}
	s3 := &State{stationPresets: make(map[int]StationPreset), presetsPath: file}
	if err := s3.loadPresets(); err != nil {
		t.Fatal(err)
	}
	if len(s3.presetList()) != 0 {
		t.Fatalf("user-deleted presets must not be re-added")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal(err)
	}
}
func TestPresetsDoNotOverwriteSurveyHistory(t *testing.T) {
	s := &State{stationPresets: map[int]StationPreset{stationKey(104.4): defaultStationPreset()}, stationRecords: map[int]*StationRecord{stationKey(104.4): {Freq: 104.4, Frames: 12, RFLevelAvg: -34, PilotAvg: 9.1}}}
	recs := s.stationList()
	if len(recs) != 1 || recs[0].Name != "Европа Плюс" || recs[0].Frames != 12 || recs[0].RFLevelAvg != -34 {
		t.Fatalf("survey/history merge failed: %#v", recs)
	}
	recs[0].Name = "modified externally"
	if s.stationPresets[stationKey(104.4)].Name != "Европа Плюс" {
		t.Fatal("not copied")
	}
}
func TestStationPresetValidation(t *testing.T) {
	for _, p := range []StationPreset{{Freq: 87.4, Name: "x"}, {Freq: 104.45, Name: "x"}, {Freq: 104.4, Name: ""}, {Freq: 104.4, Name: "bad\nstation"}, {Freq: math.NaN(), Name: "test"}} {
		if err := validatePreset(&p); err == nil {
			t.Fatalf("accepted bad preset: %#v", p)
		}
	}
}
func TestManualScanTargetsIncluded(t *testing.T) {
	auto := []ScanPoint{{Freq: 88.2, Level: -35}, {Freq: 100.1, Level: -40}}
	manual := []StationPreset{defaultStationPreset(), {Freq: 88.2, Name: "a"}}
	out := mergeSurveyTargets(auto, manual, 5)
	if len(out) != 3 || out[0].Freq != 88.2 || out[1].Freq != 100.1 || out[2].Freq != 104.4 {
		t.Fatalf("scanned stations %#v", out)
	}
}
func TestHigherFidelityAudioLowpass(t *testing.T) {
	for _, fs := range []float64{256000, 240000, 233333.333333} {
		p := NewStereoDSP(fs)
		atten := func(hz float64) float64 {
			var re, im float64
			for i, v := range p.taps {
				phase := 2 * math.Pi * hz * float64(i) / fs
				re += v * math.Cos(phase)
				im -= v * math.Sin(phase)
			}
			return 20 * math.Log10(math.Hypot(re, im))
		}
		if got := atten(15000); got < -0.3 || got > 0.3 {
			t.Fatalf("fs %.0f: 15-kHz high-end loss %.3f dB", fs, got)
		}
		if got := atten(19000); got > -65 {
			t.Fatalf("fs %.0f: pilot leaks at %.3f dB", fs, got)
		}
		if got := atten(38000); got > -70 {
			t.Fatalf("fs %.0f: 38k rejection %.3f", fs, got)
		}
	}
}
