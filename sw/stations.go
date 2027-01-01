package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// StationRecord is a per-frequency, cross-visit memory, not an RDS-verified
// station identity. Nearby co-channel transmitters cannot be distinguished.
type StationRecord struct {
	Freq              float64   `json:"freq"`
	Name              string    `json:"name,omitempty"`
	City              string    `json:"city,omitempty"`
	Note              string    `json:"note,omitempty"`
	Pinned            bool      `json:"pinned,omitempty"`
	Visits            uint64    `json:"visits"`
	Frames            uint64    `json:"frames"`
	LastSeen          string    `json:"last_seen"`
	RFLevelAvg        float64   `json:"rf_level_avg"`
	RFLevelMin        float64   `json:"rf_level_min"`
	RFLevelMax        float64   `json:"rf_level_max"`
	PeakDeviationAvg  float64   `json:"peak_deviation_avg"`
	PilotAvg          float64   `json:"pilot_avg"`
	PilotMin          float64   `json:"pilot_min"`
	PilotMax          float64   `json:"pilot_max"`
	RDSAvg            float64   `json:"rds_avg"`
	RDSLastStatus     string    `json:"rds_status,omitempty"`
	RDSPI             string    `json:"rds_pi,omitempty"`
	RDSPS             string    `json:"rds_ps,omitempty"`
	RDSRadioText      string    `json:"rds_radio_text,omitempty"`
	RDSGoodGroups     uint64    `json:"rds_good_groups,omitempty"`
	StereoBalanceAvg  float64   `json:"stereo_balance_avg"`
	StereoCorrAvg     float64   `json:"stereo_corr_avg"`
	AudioLeftRMSAvg   float64   `json:"audio_left_rms_avg_dbfs"`
	AudioRightRMSAvg  float64   `json:"audio_right_rms_avg_dbfs"`
	AudioLeftPeakMax  float64   `json:"audio_left_peak_max_dbfs"`
	AudioRightPeakMax float64   `json:"audio_right_peak_max_dbfs"`
	RDSPhaseDeg       *float64  `json:"rds_phase_deg,omitempty"`
	PilotTrail        []float64 `json:"pilot_trail,omitempty"`
	MPXAvg            []float64 `json:"mpx_avg,omitempty"`
}

// Station frequencies are rounded to broadcast channel slots of 100 kHz.
func stationKey(freq float64) int                   { return int(math.Round(freq * 10)) }
func sampleMean(old, cur float64, n uint64) float64 { return old + (cur-old)/float64(n) }

func (s *State) recordMeasurements(freq float64, m Measurements) {
	if m.FrameSeq == 0 || m.RateMSPS == 0 {
		return
	}
	key := stationKey(freq)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec := s.stationRecords[key]
	if rec == nil {
		rec = &StationRecord{Freq: float64(key) / 10}
		s.stationRecords[key] = rec
	}
	rec.Frames++
	rec.LastSeen = m.Updated
	n := rec.Frames
	rec.RFLevelAvg = sampleMean(rec.RFLevelAvg, m.DigitalPower, n)
	rec.PeakDeviationAvg = sampleMean(rec.PeakDeviationAvg, m.DeviationPeak, n)
	rec.StereoBalanceAvg = sampleMean(rec.StereoBalanceAvg, m.StereoBalanceDB, n)
	rec.StereoCorrAvg = sampleMean(rec.StereoCorrAvg, m.StereoCorrelation, n)
	// Historical station files (v0.4) have no audio dBFS fields. Avoid
	// averaging new negative-dBFS values into their legacy zero defaults.
	if n == 1 || rec.AudioLeftRMSAvg == 0 {
		rec.AudioLeftRMSAvg = m.AudioLeftRMSDBFS
	} else {
		rec.AudioLeftRMSAvg = rec.AudioLeftRMSAvg*.97 + m.AudioLeftRMSDBFS*.03
	}
	if n == 1 || rec.AudioRightRMSAvg == 0 {
		rec.AudioRightRMSAvg = m.AudioRightRMSDBFS
	} else {
		rec.AudioRightRMSAvg = rec.AudioRightRMSAvg*.97 + m.AudioRightRMSDBFS*.03
	}
	if n == 1 || rec.AudioLeftPeakMax == 0 || m.AudioLeftPeakDBFS > rec.AudioLeftPeakMax {
		rec.AudioLeftPeakMax = m.AudioLeftPeakDBFS
	}
	if n == 1 || rec.AudioRightPeakMax == 0 || m.AudioRightPeakDBFS > rec.AudioRightPeakMax {
		rec.AudioRightPeakMax = m.AudioRightPeakDBFS
	}
	if n == 1 || m.DigitalPower < rec.RFLevelMin {
		rec.RFLevelMin = m.DigitalPower
	}
	if n == 1 || m.DigitalPower > rec.RFLevelMax {
		rec.RFLevelMax = m.DigitalPower
	}
	if m.PilotPercent > 0 {
		if rec.PilotAvg == 0 {
			rec.PilotAvg = m.PilotPercent
		} else {
			rec.PilotAvg += (m.PilotPercent - rec.PilotAvg) * .025
		}
		if rec.PilotMin == 0 || m.PilotPercent < rec.PilotMin {
			rec.PilotMin = m.PilotPercent
		}
		if rec.PilotMax == 0 || m.PilotPercent > rec.PilotMax {
			rec.PilotMax = m.PilotPercent
		}
		// Numeric pilot min/avg/max is kept; long plot history is not needed.
	}
	if m.RDSSignalState != "" && m.RDSSignalState != "acquiring" {
		rec.RDSLastStatus = m.RDSSignalState
	}
	if m.RDSSignalState == "decoded" && m.RDSSubcarrierPercent > 0 {
		if rec.RDSAvg == 0 {
			rec.RDSAvg = m.RDSSubcarrierPercent
		} else {
			rec.RDSAvg += .025 * (m.RDSSubcarrierPercent - rec.RDSAvg)
		}
	}
	if m.RDS.GoodGroups > 0 {
		if m.RDS.PI != "" {
			rec.RDSPI = m.RDS.PI
		}
		if m.RDS.PS != "" {
			rec.RDSPS = m.RDS.PS
		}
		if m.RDS.RadioText != "" {
			rec.RDSRadioText = m.RDS.RadioText
		}
		if m.RDS.GoodGroups > rec.RDSGoodGroups {
			rec.RDSGoodGroups = m.RDS.GoodGroups
		}
	}
	if m.RDSPhaseDeg != nil {
		v := *m.RDSPhaseDeg
		rec.RDSPhaseDeg = &v
	}
	if len(m.MPXSpectrum) == 300 {
		if len(rec.MPXAvg) == 0 {
			rec.MPXAvg = append([]float64(nil), m.MPXSpectrum...)
		} else {
			for i, v := range m.MPXSpectrum {
				rec.MPXAvg[i] = .985*rec.MPXAvg[i] + .015*v
			}
		}
	}
}
func (s *State) stationList() []StationRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]StationRecord, 0, len(s.stationRecords)+len(s.stationPresets))
	for _, r := range s.stationRecords {
		copyR := *r
		copyR.PilotTrail = append([]float64(nil), r.PilotTrail...)
		copyR.MPXAvg = nil
		if p, ok := s.stationPresets[stationKey(copyR.Freq)]; ok {
			copyR.Name, copyR.City, copyR.Note, copyR.Pinned = p.Name, p.City, p.Note, true
		}
		out = append(out, copyR)
	}
	for key, preset := range s.stationPresets {
		if _, ok := s.stationRecords[key]; ok {
			continue
		}
		out = append(out, StationRecord{Freq: preset.Freq, Name: preset.Name, City: preset.City, Note: preset.Note, Pinned: true})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Freq < out[j].Freq })
	return out
}
func (s *State) loadStationHistory() error {
	if s.historyPath == "" {
		return nil
	}
	data, err := os.ReadFile(s.historyPath)
	if err != nil || !json.Valid(data) {
		if backup, e := os.ReadFile(s.historyPath + ".bak"); e == nil && json.Valid(backup) {
			data = backup
			err = nil
		}
	}
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	var file struct {
		Stations []StationRecord `json:"stations"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return fmt.Errorf("invalid station history: %w", err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range file.Stations {
		r := file.Stations[i]
		if r.Freq < 87.5 || r.Freq > 108 || r.Frames == 0 {
			continue
		}
		s.stationRecords[stationKey(r.Freq)] = &r
	}
	return nil
}
func (s *State) saveStationHistory() error {
	s.historyMu.Lock()
	defer s.historyMu.Unlock()
	if s.historyPath == "" {
		return nil
	}
	s.mu.RLock()
	records := make([]StationRecord, 0, len(s.stationRecords))
	for _, r := range s.stationRecords {
		cp := *r
		cp.PilotTrail = append([]float64(nil), r.PilotTrail...)
		cp.MPXAvg = append([]float64(nil), r.MPXAvg...)
		records = append(records, cp)
	}
	s.mu.RUnlock()
	sort.Slice(records, func(i, j int) bool { return records[i].Freq < records[j].Freq })
	b, err := json.MarshalIndent(struct {
		Version  int             `json:"version"`
		SavedAt  string          `json:"saved_at"`
		Stations []StationRecord `json:"stations"`
	}{1, stationTime(time.Now()).UTC().Format(time.RFC3339), records}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.historyPath), 0755); err != nil {
		return err
	}
	return storeFile(s.historyPath, b, true)
}

func stationCandidatesGo(points []ScanPoint, limit int) []ScanPoint {
	return findStations(points, limit, 5)
}

// Use the local floor because the gain and noise vary across the FM band.
func findStations(points []ScanPoint, limit int, threshold float64) []ScanPoint {
	if len(points) < 20 || limit <= 0 {
		return nil
	}
	peaks := make([]ScanPoint, 0, 32)
	for i, p := range points {
		if i > 0 && p.Level <= points[i-1].Level || i+1 < len(points) && p.Level < points[i+1].Level {
			continue
		}
		var a [24]float64
		v := a[:0]
		for j := max(0, i-12); j <= min(len(points)-1, i+12); j++ {
			if (j <= i-2 || j >= i+2) && points[j].Level > -110 {
				v = append(v, points[j].Level)
			}
		}
		if len(v) < 5 {
			continue
		}
		sort.Float64s(v)
		if p.Level-v[len(v)*3/10] >= threshold {
			peaks = append(peaks, p)
		}
	}
	sort.SliceStable(peaks, func(i, j int) bool { return peaks[i].Level > peaks[j].Level })
	peaks = peaks[:min(len(peaks), limit)]
	sort.Slice(peaks, func(i, j int) bool { return peaks[i].Freq < peaks[j].Freq })
	return peaks
}
