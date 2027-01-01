package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// StationPreset is a manually labelled frequency. This is deliberately
// independent of RF measurements and never claims RDS-verified identity.
type StationPreset struct {
	Freq float64 `json:"freq"`
	Name string  `json:"name"`
	City string  `json:"city,omitempty"`
	Note string  `json:"note,omitempty"`
}

func validatePreset(p *StationPreset) error {
	if math.IsNaN(p.Freq) || math.IsInf(p.Freq, 0) || p.Freq < 87.5 || p.Freq > 108 ||
		math.Abs(p.Freq*10-math.Round(p.Freq*10)) > 0.000001 {
		return errors.New("частота должна быть 87,5-108,0 МГц с шагом 0,1 МГц")
	}
	p.Freq = math.Round(p.Freq*10) / 10
	p.Name, p.City, p.Note = strings.TrimSpace(p.Name), strings.TrimSpace(p.City), strings.TrimSpace(p.Note)
	if p.Name == "" || utf8.RuneCountInString(p.Name) > 80 ||
		utf8.RuneCountInString(p.City) > 80 || utf8.RuneCountInString(p.Note) > 240 {
		return errors.New("название: 1-80 символов; город: до 80; примечание: до 240")
	}
	for _, value := range []string{p.Name, p.City, p.Note} {
		if strings.IndexFunc(value, unicode.IsControl) >= 0 {
			return errors.New("управляющие символы не допускаются")
		}
	}
	return nil
}

func (s *State) presetList() []StationPreset {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]StationPreset, 0, len(s.stationPresets))
	for _, p := range s.stationPresets {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Freq < out[j].Freq })
	return out
}

func (s *State) loadPresets() error {
	if s.presetsPath == "" {
		return errors.New("-presets path must not be empty")
	}
	b, err := os.ReadFile(s.presetsPath)
	if os.IsNotExist(err) {
		// A frequency identifies different stations in different cities.
		// A fresh card starts without any operator-assigned identities.
		return s.savePresetsLocked()
	}
	if err != nil {
		return err
	}
	var file struct {
		Stations []StationPreset `json:"stations"`
	}
	if err := json.Unmarshal(b, &file); err != nil {
		return fmt.Errorf("invalid station presets: %w", err)
	}
	if len(file.Stations) > 200 {
		return errors.New("too many station presets")
	}
	for _, p := range file.Stations {
		if err := validatePreset(&p); err != nil {
			return fmt.Errorf("invalid stored preset at %.2f: %w", p.Freq, err)
		}
		key := stationKey(p.Freq)
		if _, ok := s.stationPresets[key]; ok {
			return fmt.Errorf("duplicate preset %.1f", p.Freq)
		}
		s.stationPresets[key] = p
	}
	return nil
}

// savePresetsLocked must be invoked with s.mu held during HTTP updates;
// startup is single-threaded and may call it before any goroutines exist.
func (s *State) savePresetsLocked() error {
	entries := make([]StationPreset, 0, len(s.stationPresets))
	for _, p := range s.stationPresets {
		entries = append(entries, p)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Freq < entries[j].Freq })
	data, err := json.MarshalIndent(struct {
		Version  int             `json:"version"`
		Stations []StationPreset `json:"stations"`
	}{Version: 1, Stations: entries}, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.presetsPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".presets-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(append(data, '\n')); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = os.Chmod(f.Name(), 0644); err != nil {
		return err
	}
	if err = os.Rename(f.Name(), s.presetsPath); err != nil {
		return err
	}
	return syncFolder(s.presetsPath)
}

func (s *State) putPreset(p StationPreset) error {
	if err := validatePreset(&p); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := stationKey(p.Freq)
	old, had := s.stationPresets[k]
	if !had && len(s.stationPresets) >= 200 {
		return errors.New("максимум 200 станций")
	}
	s.stationPresets[k] = p
	if err := s.savePresetsLocked(); err != nil {
		if had {
			s.stationPresets[k] = old
		} else {
			delete(s.stationPresets, k)
		}
		return err
	}
	return nil
}

func (s *State) deletePreset(freq float64) error {
	if math.IsNaN(freq) || freq < 87.5 || freq > 108 || math.Abs(freq*10-math.Round(freq*10)) > 0.000001 {
		return errors.New("invalid station frequency")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := stationKey(freq)
	old, had := s.stationPresets[k]
	if !had {
		return errors.New("station not found")
	}
	delete(s.stationPresets, k)
	if err := s.savePresetsLocked(); err != nil {
		s.stationPresets[k] = old
		return err
	}
	return nil
}

// Always survey hand-entered frequencies, even if they are too weak for the
// automatic peak picker. Other detected peaks use remaining dwell slots.
func mergeSurveyTargets(auto []ScanPoint, manual []StationPreset, limit int) []ScanPoint {
	seen := make(map[int]bool)
	out := make([]ScanPoint, 0, limit)
	for _, p := range manual {
		if len(out) >= limit {
			break
		}
		k := stationKey(p.Freq)
		if !seen[k] {
			out = append(out, ScanPoint{Freq: p.Freq})
			seen[k] = true
		}
	}
	for _, p := range auto {
		if len(out) >= limit {
			break
		}
		k := stationKey(p.Freq)
		if !seen[k] {
			out = append(out, p)
			seen[k] = true
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Freq < out[j].Freq })
	return out
}
