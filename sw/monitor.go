package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const mpxRate = 256000
const publicVersion = "0.9.0-beta.10"
const projectAuthor = "Автор проекта - Денис Корякин"
const projectCredit = "Программное обеспечение и логика ПЛИС разработаны при участии ИИ GPT."
const projectTelegram = "@Denisfk1985"
const projectEmail = "denis@strezhi.ru"

type secondStat struct{ peak, sq, mpx float64 }
type survey struct {
	fileRate, fileStart                                        int
	nearLimit                                                  int64
	program                                                    programme
	profile                                                    string
	badPilot                                                   int
	id                                                         string
	freq                                                       float64
	site, station                                              string
	start                                                      time.Time
	duration                                                   int
	demo                                                       bool
	mode                                                       string
	gain                                                       int
	clips, overruns                                            uint64
	samples, over                                              int64
	high, low, sumOffset, squares, secSq, secPeak, rolling     float64
	hist                                                       [151]int64
	trace                                                      []secondStat
	frames, pilotFrames, validRDS                              int
	power, lpower, rpower, peakL, peakR, corr, pilot, rdsLevel float64
	pilotLow, pilotHigh, rfLow, rfHigh                         float64
	lastRDS                                                    RDSSnapshot
	good, bad                                                  uint64
	pilotN, phaseN                                             int
	pI, pQ, oldI, oldQ, phaseSum                               float64
	spectrum                                                   [768]float64
	specCount                                                  int
}
type surveyControl struct {
	active, last *survey
	message      string
}

func (a *survey) sample(raw, v float64) {
	if a.samples >= int64(a.duration)*mpxRate {
		return
	}
	a.samples++
	// With a 256 kHz phase discriminator, the signed difference wraps at ±128 kHz.
	if math.Abs(raw) >= 127500 {
		a.nearLimit++
	}
	a.sumOffset += raw
	a.squares += v * v
	a.secSq += v * v
	if v > a.high {
		a.high = v
	}
	if v < a.low {
		a.low = v
	}
	x := math.Abs(v)
	if x > a.secPeak {
		a.secPeak = x
	}
	if x > 75000 {
		a.over++
	}
	a.hist[min(150, int(x/1000))]++
	if a.samples%mpxRate != 0 {
		return
	}
	n := len(a.trace)
	a.rolling += a.secSq
	if n >= 60 {
		a.rolling -= a.trace[n-60].sq
	}
	a.trace = append(a.trace, secondStat{a.secPeak / 1000, a.secSq, level(2 * a.rolling / (60 * mpxRate * 19000.0 * 19000))})
	a.secPeak = 0
	a.secSq = 0
}

// The complex pilot after mixing by exp(-j*2*pi*19000*t) arrives at 16 kHz.
// Use phase increments of coherent 10 ms means, ignoring gaps without pilot.
func (a *survey) phase(i, q float64) {
	a.pI += i
	a.pQ += q
	a.pilotN++
	if a.pilotN < 160 {
		return
	}
	i = a.pI / 160
	q = a.pQ / 160
	a.pilotN = 0
	a.pI = 0
	a.pQ = 0
	if i*i+q*q < 750*750 {
		a.oldI = 0
		a.oldQ = 0
		return
	}
	if a.oldI != 0 || a.oldQ != 0 {
		a.phaseSum += math.Atan2(q*a.oldI-i*a.oldQ, i*a.oldI+q*a.oldQ) * 100 / (2 * math.Pi)
		a.phaseN++
	}
	a.oldI = i
	a.oldQ = q
}
func level(x float64) float64  { return 10 * math.Log10(math.Max(x, 1e-14)) }
func energy(x float64) float64 { return math.Pow(10, x/10) }
func (a *survey) frame(m Measurements) {
	a.frames++
	a.power += energy(m.DigitalPower)
	a.rfLow = math.Min(a.rfLow, m.DigitalPower)
	a.rfHigh = math.Max(a.rfHigh, m.DigitalPower)
	a.lpower += energy(m.AudioLeftRMSDBFS)
	a.rpower += energy(m.AudioRightRMSDBFS)
	a.peakL = math.Max(a.peakL, m.AudioLeftPeakDBFS)
	a.peakR = math.Max(a.peakR, m.AudioRightPeakDBFS)
	a.corr += m.StereoCorrelation
	if m.PilotPercent > 2 {
		a.pilotFrames++
		p := m.PilotPercent * .75
		if p < 6 || p > 7.5 {
			a.badPilot++
		}
		a.pilot += p
		a.pilotLow = math.Min(a.pilotLow, p)
		a.pilotHigh = math.Max(a.pilotHigh, p)
	}
	r := m.RDS
	prev := a.lastRDS
	if r.PI != prev.PI || r.GoodGroups < prev.GoodGroups || r.FailedGroups < prev.FailedGroups {
		prev = RDSSnapshot{}
	}
	a.good += r.GoodGroups - prev.GoodGroups
	a.bad += r.FailedGroups - prev.FailedGroups
	a.lastRDS = r
	if r.Synced && r.GoodGroups > 0 && m.RDSSignalState == "decoded" {
		a.validRDS++
		a.rdsLevel += m.RDSSubcarrierPercent * .75
	}
	// Spectrum snapshots are averaged in linear power at about 4 Hz.
	if a.frames%8 == 1 && len(m.RFSpectrum) == 768 {
		a.specCount++
		for k, v := range m.RFSpectrum {
			a.spectrum[k] += energy(v)
		}
	}
}
func (s *State) abortSurvey(reason string) {
	if s.audit.active == nil {
		return
	}
	s.audit.active = nil
	s.dsp.audit = nil
	s.dsp.stereo.meter = nil
	s.audit.message = reason
}

// Called with s.mu held from both the hardware and the demo loop.
func (s *State) auditFrame(m Measurements) {
	a := s.audit.active
	if a == nil {
		return
	}
	if s.overruns != a.overruns || s.streamError != "" {
		s.abortSurvey("Потеря отсчётов. Повторите замер.")
		return
	}
	a.frame(m)
	if len(a.trace) < a.duration {
		return
	}
	a.clips = s.clips - a.clips
	s.audit.last = a
	s.abortSurvey("")
	s.reports.enqueue(a)
}
func clean(s string, limit int) string {
	t := []rune(strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r >= 0x10000 {
			return ' '
		}
		return r
	}, s)), " "))
	return string(t[:min(limit, len(t))])
}
func (s *State) surveyAPI(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Seconds                int
		Site, Station, Profile string
		Now                    int64
		Offset                 int
		Freq                   float64
	}
	if r.Method == "POST" {
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 2048)).Decode(&req) != nil ||
			(req.Seconds != 60 && req.Seconds != 900 && req.Seconds != 3600) || req.Offset < -720 || req.Offset > 840 ||
			(req.Profile != "" && req.Profile != "auto" && req.Profile != "stereo" && req.Profile != "mono") || req.Now < 1704067200000 || req.Now > 4102444800000 {
			apiErr(w, 400, "Проверьте длительность и время ПК")
			return
		}
	}
	if r.Method == "POST" {
		s.settingsLock.Lock()
		defer s.settingsLock.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.Method {
	case "POST":
		if s.audit.active != nil || s.scanning || s.installing || !s.streaming || s.streamError != "" || ageMS(s.lastIQ) > 500 || s.settleSamples > 0 || s.dsp.latest.FrameSeq < 2 || math.Abs(s.center-req.Freq) > .0001 {
			apiErr(w, 409, "Дождитесь устойчивого приёма на выбранной частоте и завершения обхода или другого замера")
			return
		}
		s.rx.mu.Lock()
		gain, err := s.rx.read()
		s.rx.mu.Unlock()
		if err != nil {
			apiErr(w, 503, err.Error())
			return
		}
		stamp := time.UnixMilli(req.Now).In(time.FixedZone("", req.Offset*60))
		a := &survey{id: strconv.FormatInt(time.Now().UnixNano(), 10), freq: s.center, start: stamp, site: clean(req.Site, 60), station: clean(req.Station, 70), duration: req.Seconds, demo: s.demo, mode: gain.Mode, gain: gain.DB, clips: s.clips, overruns: s.overruns, rfHigh: -140, peakL: -140, peakR: -140, pilotLow: 200, lastRDS: s.dsp.latest.RDS, trace: make([]secondStat, 0, req.Seconds)}
		if p, ok := s.stationPresets[stationKey(s.center)]; ok && math.Abs(p.Freq-s.center) < .001 && a.station == "" {
			a.station = clean(p.Name, 70)
		}
		a.id = strconv.FormatInt(req.Now, 10) + "-" + a.id
		s.audit.active = a
		s.dsp.audit = a
		s.dsp.stereo.meter = a
		a.profile = req.Profile
		s.audit.message = ""
	case "DELETE":
		if a := s.audit.active; a != nil && r.URL.Query().Get("id") == a.id {
			s.abortSurvey("Замер отменён")
		}
	case "GET":
	default:
		apiErr(w, 405, "GET / POST / DELETE")
		return
	}
	if s.audit.active != nil && ageMS(s.lastIQ) > 1600 {
		s.abortSurvey("Нет потока MPX. Повторите замер.")
	}
	lang := requestLang(r)
	result := map[string]any{"active": s.audit.active != nil, "message": lang.text(s.audit.message)}
	if a := s.audit.active; a != nil {
		result["seconds"] = a.duration
		result["elapsed"] = len(a.trace)
		result["freq"] = a.freq
		result["id"] = a.id
	}
	if a := s.audit.last; a != nil {
		result["pdf"] = "/api/report.pdf?id=" + a.id
		result["last"] = fmt.Sprintf(lang.text("%.2f МГц · %s · %d мин"), a.freq, a.start.Format("02.01 15:04"), a.duration/60)
		result["quality"] = a.assessLang(lang)
		result["last_freq"] = a.freq
		result["near_limit"] = a.nearLimit
		result["peak"] = math.Max(-a.low, a.high) / 1000
		result["clips"] = a.clips
		result["good"] = a.good
		result["mpx"] = a.maxPower()
	}
	jsonReply(w, result)
}
func (a *survey) maxPower() float64 {
	p := -140.0
	for i := 59; i < len(a.trace); i++ {
		p = math.Max(p, a.trace[i].mpx)
	}
	return p
}
func (s *State) surveyPDF(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		apiErr(w, 405, "GET")
		return
	}
	s.mu.RLock()
	a := s.audit.last
	s.mu.RUnlock()
	if a == nil || a.id != r.URL.Query().Get("id") {
		apiErr(w, 404, "Отчёт недоступен. Проведите новый замер.")
		return
	}
	if !s.pdfBusy.CompareAndSwap(false, true) {
		apiErr(w, 429, "Подождите завершения формирования PDF")
		return
	}
	defer s.pdfBusy.Store(false)
	lang := requestLang(r)
	b, err := a.renderLang(lang)
	if err != nil {
		apiErr(w, 500, "Ошибка формирования PDF")
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"LibreFMscope_%.2f_%s_%s.pdf\"", a.freq, a.start.Format("20060102_150405"), lang.code()))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}
