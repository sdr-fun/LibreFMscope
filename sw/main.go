package main

import (
	"context"
	"embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

//go:embed web/index.html web/live.js web/panel.css
var assets embed.FS

type ScanPoint struct {
	Freq  float64 `json:"freq"`
	Level float64 `json:"level"`
}
type State struct {
	reboot          atomic.Bool
	reports         reportStore
	audit           surveyControl
	pdfBusy         atomic.Bool
	installing      bool
	settingsLock    sync.Mutex
	historyMu       sync.Mutex
	rx              receiver
	pl              *hardware
	archive         *Recorder
	bus             *Frames
	wide            []float64
	overruns, clips uint64

	mu              sync.RWMutex
	center          float64
	sampleRate      int
	demo            bool
	streaming       bool
	scanning        bool
	scanProgress    int
	scanErr         string
	scanInterval    time.Duration
	scanLast        time.Time
	scanModeChanged time.Time
	rxBandwidth     int
	firEnabled      bool
	firStatus       string
	firProfile      string
	streamError     string
	// Composite samples skipped during the main DDC and pilot settling time.
	settleSamples int64
	tuneEpoch     uint64

	manualTunePending bool
	iqChunks          uint64
	iqSamples         uint64
	lastIQ            time.Time
	scanPoints        []ScanPoint
	scanStage         string
	scanCancel        bool
	surveyFreq        float64
	stationRecords    map[int]*StationRecord
	stationPresets    map[int]StationPreset
	presetsPath       string
	historyPath       string
	stationDwell      time.Duration
	maxStations       int
	dsp               *DSP
	audio             *AudioHub
	phy               string
}

func (s *State) report() Status {
	s.mu.RLock()
	defer s.mu.RUnlock()
	span := float64(s.sampleRate) / float64(s.dsp.rfDecim)
	rate := s.sampleRate
	if s.pl != nil {
		span = 768000
		rate = 30720000
	}
	status := Status{s.center, rate, s.rxBandwidth, s.firEnabled, s.firStatus, span, s.demo, s.streaming, s.scanning, s.scanProgress, s.streamError, s.iqChunks, s.iqSamples, ageMS(s.lastIQ), s.dsp.Snapshot(), s.overruns, s.clips, s.wide}
	if s.bus != nil && s.bus.hires.Load() != 0 && s.dsp.detailCount >= 8192 {
		status.Stats.detail = s.dsp.detailCopy()
	}
	return status
}
func ageMS(last time.Time) int64 {
	if last.IsZero() {
		return -1
	}
	return time.Since(last).Milliseconds()
}
func (s *State) scanReport() any {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ps := make([]ScanPoint, len(s.scanPoints))
	copy(ps, s.scanPoints)
	return struct {
		Scanning        bool        `json:"scanning"`
		Progress        int         `json:"progress"`
		Error           string      `json:"error"`
		IntervalSeconds int         `json:"interval_seconds"`
		LastStarted     string      `json:"last_started"`
		Stage           string      `json:"stage"`
		SurveyFreq      float64     `json:"survey_freq"`
		Points          []ScanPoint `json:"points"`
	}{s.scanning, s.scanProgress, s.scanErr, int(s.scanInterval.Seconds()), scanLastString(s.scanLast), s.scanStage, s.surveyFreq, ps}
}

func scanLastString(last time.Time) string {
	if last.IsZero() {
		return ""
	}
	return stationTime(last).Format(time.RFC3339)
}

func jsonReply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	_ = json.NewEncoder(w).Encode(v)
}
func apiErr(w http.ResponseWriter, code int, msg string) {
	w.WriteHeader(code)
	jsonReply(w, map[string]any{"error": msg})
}

// Controller serializes commands and owns the capture worker.
type Controller struct {
	mu     sync.Mutex
	state  *State
	cancel context.CancelFunc
	done   chan struct{}
}

func (c *Controller) stop() {
	if c.cancel != nil {
		c.cancel()
		select {
		case <-c.done:
		case <-time.After(3 * time.Second):
			log.Print("capture process did not exit within 3s")
		}
		c.cancel = nil
		c.done = nil
	}
	c.state.mu.Lock()
	c.state.streaming = false
	c.state.mu.Unlock()
}
func (c *Controller) start() {
	c.state.mu.Lock()
	c.state.iqChunks = 0
	c.state.iqSamples = 0
	c.state.lastIQ = time.Time{}
	c.state.streamError = ""
	c.state.streaming = false
	c.state.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	c.cancel = cancel
	c.done = done
	go func() { defer close(done); c.runCapture(ctx) }()
}
func (c *Controller) runCapture(ctx context.Context) {
	s := c.state
	if s.demo {
		runDemo(ctx, s)
		return
	}
	if s.pl != nil {
		s.receive(ctx)
	}
}
func runDemo(ctx context.Context, s *State) {
	s.mu.Lock()
	s.streaming = true
	s.streamError = ""
	s.mu.Unlock()
	defer func() { s.mu.Lock(); s.streaming = false; s.mu.Unlock() }()
	fs := float64(s.sampleRate)
	lastRecorded := uint64(0)
	lastEpoch := ^uint64(0)
	var phase, t float64
	rdsSymbols := demoRDSLevels()
	raw := make([]byte, 4096*4)
	ticker := time.NewTicker(time.Duration(4096*1e9/fs) * time.Nanosecond)
	defer ticker.Stop()
	for ctx.Err() == nil {
		for j := 0; j < 4096; j++ {
			position := t * rdsBaud
			symbol := rdsSymbols[int(position)%len(rdsSymbols)]
			if position-math.Floor(position) >= .5 {
				symbol = -symbol
			}
			mod := (21500+7000*math.Sin(9*t))*math.Sin(2*math.Pi*1100*t) + 11000*math.Sin(2*math.Pi*1700*t)*math.Sin(2*math.Pi*38000*t) + 6750*math.Sin(2*math.Pi*19000*t) + 2800*symbol*math.Cos(2*math.Pi*57000*t)
			phase += 2 * math.Pi * mod / fs
			amp := 1200.0
			i := int16(amp * math.Cos(phase))
			q := int16(amp * math.Sin(phase))
			binary.LittleEndian.PutUint16(raw[4*j:], uint16(i))
			binary.LittleEndian.PutUint16(raw[4*j+2:], uint16(q))
			t += 1 / fs
		}
		s.mu.Lock()
		s.iqChunks++
		s.iqSamples += 4096
		s.lastIQ = time.Now()
		s.dsp.Process(raw)
		pcm := s.dsp.TakeAudio()
		s.audio.publish(pcm)
		if s.archive != nil {
			s.archive.demoPCM(pcm)
		}
		snap := s.dsp.Snapshot()
		if snap.FrameSeq != lastRecorded && snap.Updated != "" {
			s.auditFrame(snap)
		}
		freq, epoch := s.center, s.tuneEpoch
		s.mu.Unlock()
		if epoch != lastEpoch || snap.FrameSeq != lastRecorded {
			lastRecorded, lastEpoch = snap.FrameSeq, epoch
			if s.bus != nil {
				s.demoBand(snap.FrameSeq)
				s.bus.push(s.report())
			}
			s.recordMeasurements(freq, snap)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func findPhy() (string, error) {
	paths, _ := filepath.Glob("/sys/bus/iio/devices/iio:device*")
	for _, p := range paths {
		name, err := os.ReadFile(filepath.Join(p, "name"))
		if err == nil && strings.TrimSpace(string(name)) == "ad9361-phy" {
			return p, nil
		}
	}
	return "", errors.New("ad9361-phy not found under /sys/bus/iio/devices")
}

// AD936x exposes sampling_frequency and rf_bandwidth as SHARED RX
// attributes in sysfs (no voltage channel number), even though libiio
// displays them under the input voltage0 channel.
const rxSampleRateAttr = "in_voltage_sampling_frequency"
const rxBandwidthAttr = "in_voltage_rf_bandwidth"
const rxLOAttr = "out_altvoltage0_RX_LO_frequency"

func readIntAttr(phy, name string) (int, error) {
	raw, err := os.ReadFile(filepath.Join(phy, name))
	if err != nil {
		return 0, fmt.Errorf("read %s: %w", name, err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err != nil {
		return 0, fmt.Errorf("parse %s = %q: %w", name, strings.TrimSpace(string(raw)), err)
	}
	return n, nil
}
func writeAttr(phy, name, value string) error {
	path := filepath.Join(phy, name)
	// sysfs attributes must already exist. Avoid O_CREATE: on sysfs a missing
	// attribute can misleadingly return EACCES instead of ENOENT.
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("open %s: %w", path, err)
	}
	if !strings.HasSuffix(value, "\n") {
		value += "\n"
	}
	_, err = f.WriteString(value)
	closeErr := f.Close()
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if closeErr != nil {
		return fmt.Errorf("close %s: %w", path, closeErr)
	}
	return nil
}
func (c *Controller) configure(freq float64) error {
	s := c.state
	if s.pl != nil {
		s.pl.set(8, stepFor(freq))
		return nil
	}
	if s.demo {
		return nil
	}
	if err := writeAttr(s.phy, rxLOAttr, strconv.FormatInt(int64(math.Round(freq*1e6)), 10)); err != nil {
		return err
	}
	return nil
}

func (c *Controller) tune(freq float64) error {
	if math.IsNaN(freq) || math.IsInf(freq, 0) || freq < 87.5 || freq > 108 {
		return errors.New("frequency must be between 87.5 and 108 MHz")
	}
	s := c.state
	c.mu.Lock()
	defer c.mu.Unlock()
	s.mu.Lock()
	if s.scanning {
		s.scanCancel = true
		s.manualTunePending = true
	}
	return c.changeLocked(freq)
}

// Requires the state mutex. Releasing it publishes the new channel atomically.
func (c *Controller) changeLocked(freq float64) error {
	s := c.state
	if err := c.configure(freq); err != nil {
		s.mu.Unlock()
		return err
	}
	s.abortSurvey("Замер прерван при перестройке частоты")
	s.center = freq
	s.tuneEpoch++
	s.dsp = s.processor()
	// The FPGA keeps the archive and panorama running throughout this retune.
	if s.pl != nil {
		s.settleSamples = 6144
	} else if !s.demo && c.cancel != nil {
		s.settleSamples = int64(float64(s.sampleRate) * .16)
	} else {
		s.settleSamples = 0
	}
	key := stationKey(freq)
	if r := s.stationRecords[key]; r != nil {
		r.Visits++
	} else {
		s.stationRecords[key] = &StationRecord{Freq: float64(key) / 10, Visits: 1}
	}
	s.audio.flush()
	s.mu.Unlock()
	if c.cancel == nil {
		c.start()
	}
	return nil
}
func (c *Controller) scan() error {
	s := c.state
	s.mu.Lock()
	if s.audit.active != nil || s.installing {
		s.mu.Unlock()
		return errors.New("Дождитесь завершения замера или обновления")
	}
	if s.scanning {
		s.mu.Unlock()
		return errors.New("scan already running")
	}
	if s.pl == nil || !s.streaming {
		s.mu.Unlock()
		return errors.New("Нет сигнала ПЛИС")
	}
	s.scanning = true
	s.scanLast = time.Now()
	s.scanProgress = 0
	s.scanErr = ""
	s.scanStage = "spectrum"
	s.scanCancel = false
	s.surveyFreq = 0
	s.manualTunePending = false
	s.mu.Unlock()
	go c.scanTask()
	return nil
}
func (c *Controller) scanTask() {
	s := c.state
	s.mu.RLock()
	original := s.center
	pts := s.scanPoints
	s.mu.RUnlock()
	targets := mergeSurveyTargets(findStations(pts, s.maxStations, float64(s.rx.threshold())), s.presetList(), s.maxStations)
	for k, p := range targets {
		s.mu.Lock()
		if s.scanCancel {
			s.mu.Unlock()
			break
		}
		s.scanStage = "measuring"
		s.scanProgress = k * 100 / len(targets)
		s.surveyFreq = p.Freq
		if err := c.changeLocked(p.Freq); err != nil {
			break
		}
		for t := time.Duration(0); t < s.stationDwell; t += 100 * time.Millisecond {
			time.Sleep(100 * time.Millisecond)
			s.mu.RLock()
			aborted := s.scanCancel
			s.mu.RUnlock()
			if aborted {
				break
			}
		}
	}
	s.mu.Lock()
	s.scanning = false
	s.surveyFreq = 0
	s.scanStage = "complete"
	s.scanProgress = 100
	if s.scanCancel {
		s.scanStage = "interrupted"
	}
	if s.manualTunePending {
		s.mu.Unlock()
	} else {
		_ = c.changeLocked(original)
	}
}
func main() {
	listen := flag.String("listen", ":80", "HTTP listening address (LAN only; no authentication)")
	freq := flag.Float64("freq", 104.4, "initial station frequency in MHz")
	scanEvery := flag.Duration("scan-every", 0, "automatic FM band scan interval (0=off, e.g. 5m)")
	historyFile := flag.String("history", "data/stations.json", "station history JSON path; empty disables persistence")
	presetsFile := flag.String("presets", "data/presets.json", "user-editable frequency presets JSON path")
	stationDwell := flag.Duration("dwell", 3600*time.Millisecond, "per-station MPX/RDS survey dwell (>=900ms)")
	maxStations := flag.Int("max-stations", 48, "max distinct RF peaks visited after full-band scan (1-100)")
	demo := flag.Bool("demo", false, "run synthetic signals without an SDR")

	archiveDir := flag.String("archive", "data/archive", "MP3 folder")
	reportDir := flag.String("reports", "data/reports", "saved report folder, empty disables persistence")
	extract := flag.Bool("extract", false, "verify installed application update at boot")
	initNet := flag.Bool("network-init", false, "load the SD Ethernet profile for /init")
	flag.Parse()
	if *initNet {
		bootNetwork()
		return
	}
	if *extract {
		if e := extractApp(); e != nil {
			log.Fatal(e)
		}
		return
	}
	if !managedRevision() {
		log.Fatal("invalid release number")
	}
	if !validFreq(*freq) {
		log.Fatal("frequency out of range")
	}
	if *stationDwell < 900*time.Millisecond || *stationDwell > 10*time.Second {
		log.Fatal("-dwell must be 900ms..10s")
	}
	if *maxStations < 1 || *maxStations > 100 {
		log.Fatal("-max-stations must be 1..100")
	}
	if *scanEvery < 0 {
		log.Fatal("-scan-every must be nonnegative")
	}
	fs := 256000
	s := &State{center: *freq, sampleRate: fs, rxBandwidth: 256000, scanInterval: *scanEvery, demo: *demo, dsp: NewDSP(float64(fs)), audio: NewAudioHub(), stationRecords: make(map[int]*StationRecord), stationPresets: make(map[int]StationPreset), presetsPath: *presetsFile, historyPath: *historyFile, stationDwell: *stationDwell, maxStations: *maxStations}
	if err := s.loadPresets(); err != nil {
		log.Printf("load station presets: %v", err)
	}
	if err := s.loadStationHistory(); err != nil {
		log.Printf("load station history: %v", err)
	}

	s.bus = newFrames()
	if !*demo && *archiveDir == "/proc/fmscope-no-sd" {
		*reportDir = ""
	}
	s.reports.open(*reportDir)
	http.HandleFunc("/api/reports", s.reports.list)
	http.HandleFunc("/api/reports/pdf", s.reports.pdf)
	s.rx.settings = receiverSettings{Mode: "slow_attack", DB: 35, Threshold: 5, Demo: *demo}
	http.HandleFunc("/api/receiver", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			s.settingsLock.Lock()
			defer s.settingsLock.Unlock()
			s.mu.RLock()
			busy := s.audit.active != nil || s.installing
			s.mu.RUnlock()
			if busy {
				apiErr(w, 409, "Настройки зафиксированы на время замера или обновления")
				return
			}
		}
		s.rx.handle(w, r)
	})
	http.HandleFunc("/api/report", s.surveyAPI)
	http.HandleFunc("/api/report.pdf", s.surveyPDF)
	s.archive = newRecorder(*archiveDir)
	s.archive.demo = *demo
	c := &Controller{state: s}
	if !*demo {
		pl, err := openHardware(*freq)
		if err != nil {
			s.streamError = err.Error()
			log.Print(err)
		} else {
			s.pl = pl
			s.rx.phy, _ = findPhy()
			s.sampleRate = 256000
			s.rxBandwidth = 26000000
			s.firEnabled = true
			s.firStatus = "ПЛИС · CIC ×40 · FIR ×3"
			s.dsp = s.processor()
			s.archive.hw = pl
			s.archive.initTuners()
			if pl.clock != nil {
				go s.clockLoop()
			}
			c.start()
		}
	} else {
		c.start()
	}
	output := newOutputBank(s.audio, s.archive, !*demo && s.pl != nil && *archiveDir == "data/archive", "data")
	profile, managed := readProfile(activeNetwork)
	if !managed {
		profile = netProfile{netSettings{"fmscope", "static", directIP, 24}, legacyMAC}
	}
	if !*demo {
		go watchEthernet(profile.Name, output)
	}
	http.HandleFunc("/api/clock", s.clockAPI)
	ts := newTimeService("data/time.json", !*demo && managed && *archiveDir == "data/archive")
	http.HandleFunc("/api/time", ts.handler(s))
	http.HandleFunc("/api/aoip", output.handle)
	http.HandleFunc("/api/aoip.sdp", output.handle)
	http.HandleFunc("/api/frames", s.bus.stream)
	http.HandleFunc("/api/archive", s.archive.handle)
	http.HandleFunc("/api/file", s.archive.download)
	http.HandleFunc("/device.xml", description)
	// Periodically checkpoint long-term station history, including manual tunes.
	go func() {
		ticker := time.NewTicker(60 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			if err := s.saveStationHistory(); err != nil {
				log.Printf("history checkpoint: %v", err)
			}
		}
	}()
	// Surveys retune only the primary digital downconverter.
	go func() {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		start := time.Now()
		for range ticker.C {
			s.mu.RLock()
			interval, last, active := s.scanInterval, s.scanLast, s.scanning || s.audit.active != nil
			changed := s.scanModeChanged
			isDemo := s.demo
			s.mu.RUnlock()
			if isDemo || interval == 0 || active {
				continue
			}
			if changed.After(last) {
				last = changed
			}
			if last.IsZero() {
				last = start
			}
			if time.Since(last) >= interval {
				if err := c.scan(); err != nil {
					log.Printf("automatic scan: %v", err)
				}
			}
		}
	}()
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt, syscall.SIGTERM)
	http.HandleFunc("/api/network", s.networkAPI("data/network.json", profile, managed && !*demo && *archiveDir == "data/archive", interrupts))
	http.HandleFunc("/api/update", s.updater(interrupts))
	go func() {
		<-interrupts
		log.Print("shutting down capture")
		if err := s.saveStationHistory(); err != nil {
			log.Printf("save station history: %v", err)
		}
		c.mu.Lock()
		c.stop()
		if s.pl != nil {
			s.settingsLock.Lock()
			s.pl.set(4, 0)
		}
		output.shutdown()
		s.archive.shutdown()
		c.mu.Unlock()
		if s.reboot.Load() {
			rebootBoard()
		}
		os.Exit(0)
	}()
	http.HandleFunc("/api/audio", func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		rate := s.dsp.AudioSampleRate()
		s.mu.RUnlock()
		s.audio.serveHTTP(w, r, rate)
	})
	http.HandleFunc("/api/audio-wav", func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		rate := s.dsp.AudioSampleRate()
		s.mu.RUnlock()
		s.audio.serveWAV(w, r, rate)
	})
	http.HandleFunc("/api/audio-info", func(w http.ResponseWriter, r *http.Request) {
		s.mu.RLock()
		rate := s.dsp.AudioSampleRate()
		scanning := s.scanning
		s.mu.RUnlock()
		jsonReply(w, map[string]any{"sample_rate": rate, "channels": 2, "codec": "pcm_s16le", "deemphasis_us": 50, "listeners": s.audio.count(), "scanning": scanning})
	})
	http.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			apiErr(w, 405, "GET only")
			return
		}
		jsonReply(w, s.report())
	})
	http.HandleFunc("/api/rds", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			apiErr(w, 405, "GET only")
			return
		}
		s.mu.RLock()
		freq := s.center
		m := s.dsp.Snapshot()
		s.mu.RUnlock()
		jsonReply(w, map[string]any{"freq": freq, "updated": m.Updated, "rds": m.RDS})
	})
	http.HandleFunc("/api/scan", func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "GET" {
			jsonReply(w, s.scanReport())
			return
		}
		if r.Method == "DELETE" {
			s.mu.Lock()
			s.scanCancel = true
			s.mu.Unlock()
			jsonReply(w, map[string]any{"ok": true, "stopping": true})
			return
		}
		if r.Method != "POST" {
			apiErr(w, 405, "GET/POST only")
			return
		}
		if err := c.scan(); err != nil {
			apiErr(w, 409, err.Error())
			return
		}
		jsonReply(w, map[string]any{"ok": true})
	})
	http.HandleFunc("/api/scan-settings", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			apiErr(w, 405, "POST only")
			return
		}
		var body struct {
			IntervalSeconds int `json:"interval_seconds"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&body); err != nil {
			apiErr(w, 400, err.Error())
			return
		}
		if body.IntervalSeconds != 0 && body.IntervalSeconds != 120 && body.IntervalSeconds != 300 && body.IntervalSeconds != 600 {
			apiErr(w, 400, "interval must be 0, 120, 300 or 600 seconds")
			return
		}
		s.mu.Lock()
		s.scanInterval = time.Duration(body.IntervalSeconds) * time.Second
		// Scheduling starts from this adjustment. No unexpected immediate retune.
		s.scanModeChanged = time.Now()
		s.mu.Unlock()
		jsonReply(w, map[string]any{"ok": true, "interval_seconds": body.IntervalSeconds})
	})
	http.HandleFunc("/api/presets", func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			jsonReply(w, map[string]any{"stations": s.presetList()})
		case http.MethodPost:
			var preset StationPreset
			if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&preset); err != nil {
				apiErr(w, 400, err.Error())
				return
			}
			if err := s.putPreset(preset); err != nil {
				apiErr(w, 400, err.Error())
				return
			}
			jsonReply(w, map[string]any{"ok": true, "station": preset})
		case http.MethodDelete:
			f, err := strconv.ParseFloat(r.URL.Query().Get("freq"), 64)
			if err != nil {
				apiErr(w, 400, "invalid freq")
				return
			}
			if err = s.deletePreset(f); err != nil {
				apiErr(w, 400, err.Error())
				return
			}
			jsonReply(w, map[string]any{"ok": true})
		default:
			apiErr(w, 405, "GET/POST/DELETE only")
		}
	})
	http.HandleFunc("/api/stations", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			apiErr(w, 405, "GET only")
			return
		}
		jsonReply(w, map[string]any{"stations": s.stationList(), "count": len(s.stationList())})
	})
	http.HandleFunc("/api/tune", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			apiErr(w, 405, "POST only")
			return
		}
		var body struct {
			MHz float64 `json:"mhz"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 1024)).Decode(&body); err != nil {
			apiErr(w, 400, err.Error())
			return
		}
		if !s.demo && s.pl == nil {
			apiErr(w, 503, "ПЛИС недоступна")
			return
		}
		if err := c.tune(body.MHz); err != nil {
			apiErr(w, 400, err.Error())
			return
		}
		jsonReply(w, map[string]any{"ok": true, "mhz": body.MHz})
	})
	css, _ := assets.ReadFile("web/panel.css")
	http.HandleFunc("/panel.css", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(css)
	})
	liveJS, _ := assets.ReadFile("web/live.js")
	liveEN := englishAsset(liveJS)
	http.HandleFunc("/live.js", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if requestLang(r) == en {
			_, _ = w.Write(liveEN)
		} else {
			_, _ = w.Write(liveJS)
		}
	})
	html, err := assets.ReadFile("web/index.html")
	if err != nil {
		log.Fatal(err)
	}
	html = []byte(strings.ReplaceAll(string(html), "{{REVISION}}", strconv.Itoa(appRevision)))
	pageEN := englishAsset(html)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		if requestLang(r) == en {
			_, _ = w.Write(pageEN)
		} else {
			_, _ = w.Write(html)
		}
	})
	log.Printf("FMscope %s, demo=%t", *listen, *demo)
	log.Fatal(http.ListenAndServe(*listen, nil))
}

type Status struct {
	Freq         float64      `json:"freq"`
	Fs           int          `json:"sample_rate"`
	BW           int          `json:"rx_bandwidth_hz"`
	FIREnabled   bool         `json:"fir_enabled"`
	FIRStatus    string       `json:"fir_status"`
	RFSpanHz     float64      `json:"rf_span_hz"`
	Demo         bool         `json:"demo"`
	Streaming    bool         `json:"streaming"`
	Scanning     bool         `json:"scanning"`
	ScanProgress int          `json:"scan_progress"`
	Error        string       `json:"error"`
	IQChunks     uint64       `json:"iq_chunks"`
	IQSamples    uint64       `json:"iq_samples"`
	IQAgeMS      int64        `json:"iq_age_ms"`
	Stats        Measurements `json:"measurements"`
	Overruns     uint64       `json:"overruns"`
	Clips        uint64       `json:"clips"`
	Wide         []float64    `json:"wide"`
}
