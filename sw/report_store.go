package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Save the original reports alongside numerical values. Historical scores
// and PDFs must not change after a future firmware or grading update.
const reportLimit = 100

var reportName = regexp.MustCompile(`^FM-[0-9]{13}-[0-9]{1,20}\.zip$`)

type savedReport struct {
	ID, Build, Station, Site, Start, Mode, Profile, PI, PS     string
	Demo                                                       bool
	Frequency                                                  float64
	Gain, Seconds                                              int
	Clips, Valid, Errors                                       uint64
	Score                                                      *float64
	RF, Offset, Peak, RMS, Power, Over, PilotRate, Left, Right float64
	Pilot, PilotHz, Balance, Correlation                       *float64
	Quiet                                                      int
}
type reportStore struct {
	mu      sync.RWMutex
	dir     string
	records []savedReport
	writing bool
	failed  bool
}

func (a *survey) summary() savedReport {
	seconds := float64(a.duration)
	nf, n := float64(a.frames), float64(a.samples)
	profile := a.profile
	if profile == "" {
		profile = "auto"
	}
	r := savedReport{ID: a.id, Build: publicVersion, Station: a.station, Site: a.site, Start: a.start.Format("02.01.2006 15:04:05 -07:00"),
		Mode: a.mode, Profile: profile, Demo: a.demo, Frequency: a.freq, Gain: a.gain, Seconds: int(seconds),
		Clips: a.clips, Valid: a.good, Errors: a.bad, RF: level(a.power / nf), Offset: a.sumOffset / n, Peak: math.Max(-a.low, a.high) / 1e3,
		RMS: math.Sqrt(a.squares/n) / 1e3, Power: a.maxPower(), Over: 100 * float64(a.over) / n, PilotRate: 100 * float64(a.pilotFrames) / nf,
		Left: level(a.lpower / nf), Right: level(a.rpower / nf), Quiet: a.program.longQuiet}
	if a.good > 0 {
		r.PI = a.lastRDS.PI
		r.PS = clean(a.lastRDS.PS, 16)
		if r.Station == "" {
			r.Station = r.PS
		}
	}
	if a.pilotFrames*2 > a.frames {
		x := a.pilot / float64(a.pilotFrames)
		r.Pilot = &x
		if a.phaseN >= a.duration*50 {
			hz := 19000 + a.phaseSum/float64(a.phaseN)
			r.PilotHz = &hz
		}
		if a.rpower > 0 && a.lpower > 0 {
			b, c := level(a.lpower/a.rpower), a.corr/nf
			r.Balance = &b
			r.Correlation = &c
		}
	}
	r.Score = a.assess().Score
	return r
}

func member(path, name string, maxSize int64) ([]byte, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	f, err := z.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if int64(len(data)) > maxSize {
		return nil, fmt.Errorf("report member too large")
	}
	return data, err
}

func (h *reportStore) path(id string) string { return filepath.Join(h.dir, "FM-"+id+".zip") }

// Load only the small summaries at boot. Ignore incomplete writes, unrelated
// files and corrupt packages. Never derive a path from an HTTP id directly.
func (h *reportStore) open(dir string) {
	h.dir = dir
	if dir == "" {
		return
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		h.failed = true
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		h.failed = true
		return
	}
	for i := len(entries) - 1; i >= 0 && len(h.records) < reportLimit; i-- {
		f := entries[i]
		if !f.Type().IsRegular() || !reportName.MatchString(f.Name()) {
			continue
		}
		data, err := member(filepath.Join(dir, f.Name()), "summary.json", 32<<10)
		var entry savedReport
		if err != nil || json.Unmarshal(data, &entry) != nil || "FM-"+entry.ID+".zip" != f.Name() || !validFreq(entry.Frequency) || entry.Seconds <= 0 {
			log.Printf("Ignoring damaged report %s", f.Name())
			continue
		}
		h.records = append(h.records, entry)
	}
}

func packageReport(a *survey, r savedReport) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	write := func(name string, data []byte) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	data, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	if err = write("summary.json", data); err != nil {
		return nil, err
	}
	for _, l := range []language{ru, en} {
		b, err := a.renderLang(l)
		if err != nil {
			return nil, err
		}
		if err = write(l.code()+".pdf", b); err != nil {
			return nil, err
		}
	}
	if err = z.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Called once, only for completed, immutable surveys. PDF work and disk I/O
// run outside the receiver lock. On write failure retain the latest result
// in memory and leave previously saved files intact.
func (h *reportStore) enqueue(a *survey) {
	if h.dir == "" {
		return
	}
	h.mu.Lock()
	if h.writing {
		h.failed = true
		h.mu.Unlock()
		return
	}
	h.writing = true
	h.mu.Unlock()
	go func() {
		err := h.save(a)
		h.mu.Lock()
		h.failed = err != nil
		h.writing = false
		h.mu.Unlock()
		if err != nil {
			log.Printf("Saving FM report: %v", err)
		}
	}()
}
func (h *reportStore) save(a *survey) error {
	r := a.summary()
	if !reportName.MatchString("FM-" + r.ID + ".zip") {
		return fmt.Errorf("invalid report ID")
	}
	data, err := packageReport(a, r)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(h.dir, 0755); err != nil {
		return err
	}
	if freeSpace(h.dir) < reserve+uint64(len(data)) {
		return fmt.Errorf("low storage")
	}
	if err = storeFile(h.path(r.ID), data, false); err != nil {
		return err
	}
	h.mu.Lock()
	h.records = append(h.records, r)
	sort.SliceStable(h.records, func(i, j int) bool { return h.records[i].ID > h.records[j].ID })
	var old string
	if len(h.records) > reportLimit {
		old = h.records[reportLimit].ID
		h.records = h.records[:reportLimit]
	}
	h.mu.Unlock()
	if old != "" {
		return os.Remove(h.path(old))
	}
	return nil
}
func (h *reportStore) list(w http.ResponseWriter, req *http.Request) {
	if req.Method != "GET" {
		apiErr(w, 405, "GET")
		return
	}
	h.mu.RLock()
	records := append([]savedReport{}, h.records...)
	writing, failed := h.writing, h.failed
	h.mu.RUnlock()
	w.Header().Set("Cache-Control", "no-store")
	jsonReply(w, map[string]any{"items": records, "writing": writing, "failed": failed, "enabled": h.dir != "", "limit": reportLimit})
}
func (h *reportStore) pdf(w http.ResponseWriter, req *http.Request) {
	if req.Method != "GET" {
		apiErr(w, 405, "GET")
		return
	}
	id := req.URL.Query().Get("id")
	h.mu.RLock()
	var match savedReport
	for _, r := range h.records {
		if r.ID == id {
			match = r
			break
		}
	}
	h.mu.RUnlock()
	if match.ID == "" {
		apiErr(w, 404, "Report not found")
		return
	}
	lang := requestLang(req).code()
	b, err := member(h.path(match.ID), lang+".pdf", 2<<20)
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF-")) {
		apiErr(w, 500, "Could not read the saved report")
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"LibreFMscope_%.2f_%s_%s.pdf\"", match.Frequency, strings.Split(match.ID, "-")[0], lang))
	w.Write(b)
}
