package main

// RDS 57-kHz decoder for the legacy 1187.5 bit/s RDS (stream 0).
// Carrier recovery, fractional Manchester timing search, differential
// decoding, (26,16) block CRC and supported group interpretation.
// The RX path is read-only: this module never touches AD936x registers.

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

const (
	rdsBaud                = 1187.5
	rdsPoly         uint32 = 0x5b9
	rdsMask         uint32 = (1 << 26) - 1
	rdsOffsetA      uint32 = 0x0fc
	rdsOffsetB      uint32 = 0x198
	rdsOffsetC      uint32 = 0x168
	rdsOffsetCP     uint32 = 0x350
	rdsOffsetD      uint32 = 0x1b4
	rdsTimingPhases        = 16
)

var rdsPTYEurope = []string{
	"None", "News", "Current affairs", "Information", "Sport", "Education",
	"Drama", "Culture", "Science", "Varied", "Pop music", "Rock music",
	"Easy listening", "Light classical", "Serious classical", "Other music",
	"Weather", "Finance", "Children", "Social affairs", "Religion", "Phone-in",
	"Travel", "Leisure", "Jazz", "Country", "National music", "Oldies",
	"Folk music", "Documentary", "Alarm test", "Alarm",
}

type RDSGroupEvent struct {
	Type string `json:"type"`
	PI   string `json:"pi"`
	Data string `json:"data"`
}

type RDSSnapshot struct {
	AgeMS        int64             `json:"age_ms"`
	Synced       bool              `json:"synced"`
	PI           string            `json:"pi"`
	PS           string            `json:"ps"`
	RadioText    string            `json:"radio_text"`
	PTY          int               `json:"pty"`
	PTYName      string            `json:"pty_name"`
	TP           bool              `json:"tp"`
	TA           bool              `json:"ta"`
	Music        bool              `json:"music"`
	AF           []float64         `json:"af"`
	CT           string            `json:"ct"`
	GroupCounts  map[string]uint64 `json:"group_counts"`
	Recent       []RDSGroupEvent   `json:"recent"`
	GoodGroups   uint64            `json:"good_groups"`
	FailedGroups uint64            `json:"failed_groups"`
	CRCOKPercent float64           `json:"crc_ok_percent"`
	LastGroup    string            `json:"last_group"`
	Status       string            `json:"status"`
}

func rdsRemainder(block uint32) uint32 {
	for bit := 25; bit >= 10; bit-- {
		if block&(1<<uint(bit)) != 0 {
			block ^= rdsPoly << uint(bit-10)
		}
	}
	return block & 0x3ff
}
func rdsValid(word uint32, offset uint32) bool { return rdsRemainder(word) == offset }
func rdsData(word uint32) uint16               { return uint16(word >> 10) }

type rdsCandidate struct {
	nextBit uint64
	stage   int
	data    [4]uint16
}
type rdsHyp struct {
	lastRaw    bool
	havePrev   bool
	shift      uint32
	index      uint64
	candidates []rdsCandidate
}

// Feed one *differentially encoded* Manchester symbol decision. A successful
// group requires four independently CRC-valid 26-bit codewords, in order.
func (h *rdsHyp) feedSymbol(raw bool) (group [4]uint16, valid bool) {
	if !h.havePrev {
		h.lastRaw = raw
		h.havePrev = true
		return group, false
	}
	bit := raw != h.lastRaw
	h.lastRaw = raw
	h.index++
	h.shift = (h.shift << 1) & rdsMask
	if bit {
		h.shift |= 1
	}
	pending := h.candidates[:0]
	for _, c := range h.candidates {
		if h.index == c.nextBit {
			offset := rdsOffsetB
			if c.stage == 2 {
				offset = rdsOffsetC
			}
			if c.stage == 3 {
				offset = rdsOffsetD
			}
			ok := rdsValid(h.shift, offset)
			if c.stage == 2 {
				ok = ok || rdsValid(h.shift, rdsOffsetCP)
			}
			if ok {
				c.data[c.stage] = rdsData(h.shift)
				c.stage++
				if c.stage == 4 {
					h.candidates = nil
					return c.data, true
				}
				c.nextBit += 26
				pending = append(pending, c)
			}
		} else if h.index < c.nextBit {
			pending = append(pending, c)
		}
	}
	h.candidates = pending
	if rdsValid(h.shift, rdsOffsetA) && len(h.candidates) < 5 {
		h.candidates = append(h.candidates, rdsCandidate{nextBit: h.index + 26, stage: 1, data: [4]uint16{rdsData(h.shift)}})
	}
	return group, false
}

type RDSDecoder struct {
	inputRate        float64
	decim            int
	decimStep        int
	fs               float64
	lpAlpha          float64
	i2, q2           float64
	phaseR, phaseI   float64
	phaseAlpha       float64
	lastCarrierPhase float64
	phaseValid       bool
	ring             [128]float64
	sampleIndex      int64
	nextBit          float64
	phases           [rdsTimingPhases]rdsHyp
	selected         int
	lastGoodSample   int64
	expectedNextBit  uint64
	state            RDSSnapshot
	psChars          [8]rune
	psMask           uint8
	rtChars          [64]rune
	rtMask           uint16
	rtAB             int
	rtIsShort        bool
	afSet            map[int]bool
}

func NewRDSDecoder(fs float64) *RDSDecoder {
	decim := int(math.Round(fs / 16000))
	if decim < 1 {
		decim = 1
	}
	downFs := fs / float64(decim)
	r := &RDSDecoder{
		inputRate: fs, decim: decim, fs: downFs,
		lpAlpha:    1 - math.Exp(-2*math.Pi*2450/fs),
		phaseAlpha: 1 - math.Exp(-1/(downFs*0.05)),
		nextBit:    60, selected: -1, rtAB: -1, afSet: make(map[int]bool),
	}
	r.state.GroupCounts = make(map[string]uint64)
	r.state.Status = "Ожидание RDS-синхронизации"
	for i := range r.psChars {
		r.psChars[i] = ' '
	}
	for i := range r.rtChars {
		r.rtChars[i] = ' '
	}
	return r
}

// Feed complex 57 kHz baseband (I/Q, already low-passed in StereoDSP).
// pilotPhase is the phase of the recovered 19 kHz tone relative to the 19k NCO.
// Following the third harmonic compensates even a slightly offset pilot clock.
func (r *RDSDecoder) Feed(i, q, pilotI, pilotQ float64) {
	r.i2 += r.lpAlpha * (i - r.i2)
	r.q2 += r.lpAlpha * (q - r.q2)
	r.decimStep++
	if r.decimStep < r.decim {
		return
	}
	r.decimStep = 0
	i, q = r.i2, r.q2
	if math.Hypot(pilotI, pilotQ) > 700 {
		pilotPhase := math.Atan2(pilotQ, pilotI)
		c, s := math.Cos(3*pilotPhase), math.Sin(3*pilotPhase)
		i, q = i*c+q*s, q*c-i*s
	}
	r.phaseR += r.phaseAlpha * (i*i - q*q - r.phaseR)
	r.phaseI += r.phaseAlpha * (2*i*q - r.phaseI)
	carrierPhase := .5 * math.Atan2(r.phaseI, r.phaseR)
	// Squared-carrier recovery has an intrinsic pi ambiguity. At a phase
	// near +/-pi/2, atan2 jumps between +/-pi: unwrap by multiples of pi
	// or the projected baseband flips sign, corrupting differential bits.
	if r.phaseValid {
		for carrierPhase-r.lastCarrierPhase > math.Pi/2 {
			carrierPhase -= math.Pi
		}
		for carrierPhase-r.lastCarrierPhase < -math.Pi/2 {
			carrierPhase += math.Pi
		}
	}
	// Keep the unwrapped phase bounded during days of continuous reception.
	for carrierPhase > 2*math.Pi {
		carrierPhase -= 2 * math.Pi
	}
	for carrierPhase < -2*math.Pi {
		carrierPhase += 2 * math.Pi
	}
	r.lastCarrierPhase = carrierPhase
	r.phaseValid = true
	value := i*math.Cos(carrierPhase) + q*math.Sin(carrierPhase)
	r.sampleIndex++
	r.ring[r.sampleIndex%128] = value
	for float64(r.sampleIndex) >= r.nextBit {
		period := r.fs / rdsBaud
		for k := 0; k < rdsTimingPhases; k++ {
			// One full Manchester bit, 16 fractional matched-filter taps.
			end := r.nextBit - period + period*float64(k)/rdsTimingPhases
			var metric float64
			for tap := 0; tap < 16; tap++ {
				at := end - period + (float64(tap)+.5)*period/16
				v := r.interpolate(at)
				if tap < 8 {
					metric += v
				} else {
					metric -= v
				}
			}
			group, ok := r.phases[k].feedSymbol(metric > 0)
			if ok {
				// Every phase validates four CRC blocks. Accept the first good phase
				// of a new group, suppress the same group on adjacent phases.
				if r.selected < 0 || r.sampleIndex-r.lastGoodSample > int64(r.fs*0.080) {
					r.selected = k
					r.lastGoodSample = r.sampleIndex
					r.expectedNextBit = r.phases[k].index + 104
					r.state.Synced = true
					r.parseGroup(group)
				}
			}
		}
		if r.selected >= 0 && r.phases[r.selected].index > r.expectedNextBit+1 {
			r.state.FailedGroups++
			r.expectedNextBit = r.phases[r.selected].index + 104
		}
		if r.selected >= 0 && r.sampleIndex-r.lastGoodSample > int64(r.fs*3) {
			r.selected = -1
			r.state.Synced = false
			r.state.Status = "Потеря CRC-синхронизации"
		}
		r.nextBit += period
	}
}
func (r *RDSDecoder) interpolate(x float64) float64 {
	idx := int64(math.Floor(x))
	fraction := x - float64(idx)
	return r.ring[idx%128]*(1-fraction) + r.ring[(idx+1)%128]*fraction
}
func (r *RDSDecoder) parseGroup(g [4]uint16) {
	a, b, c, d := g[0], g[1], g[2], g[3]
	typ := int((b >> 12) & 15)
	version := "A"
	if b&(1<<11) != 0 {
		version = "B"
	}
	kind := fmt.Sprintf("%d%s", typ, version)
	if newPI := fmt.Sprintf("%04X", a); r.state.PI != "" && newPI != r.state.PI {
		r.state = RDSSnapshot{Synced: true, GroupCounts: make(map[string]uint64)}
		r.psMask = 0
		r.rtMask = 0
		r.rtAB = -1
		r.afSet = make(map[int]bool)
	}
	r.state.GoodGroups++
	r.state.GroupCounts[kind]++
	r.state.PI = fmt.Sprintf("%04X", a)
	r.state.PTY = int((b >> 5) & 31)
	r.state.PTYName = rdsPTYEurope[r.state.PTY]
	r.state.TP = b&(1<<10) != 0
	if typ == 0 {
		r.state.TA = b&(1<<4) != 0
		r.state.Music = b&(1<<3) != 0
		segment := int(b & 3)
		r.psChars[2*segment] = rdsChar(byte(d >> 8))
		r.psChars[2*segment+1] = rdsChar(byte(d))
		r.psMask |= 1 << uint(segment)
		if r.psMask == 15 {
			r.state.PS = strings.TrimSpace(string(r.psChars[:]))
		}
		if version == "A" {
			r.addAF(byte(c >> 8))
			r.addAF(byte(c))
		}
	}
	if typ == 2 {
		ab := int((b >> 4) & 1)
		if ab != r.rtAB || (version == "B") != r.rtIsShort {
			r.rtAB = ab
			r.rtIsShort = version == "B"
			r.rtMask = 0
			r.state.RadioText = ""
			for i := range r.rtChars {
				r.rtChars[i] = ' '
			}
		}
		segment := int(b & 15)
		step := 4
		if version == "B" {
			step = 2
		}
		pos := step * segment
		if version == "A" {
			r.rtChars[pos] = rdsChar(byte(c >> 8))
			r.rtChars[pos+1] = rdsChar(byte(c))
			r.rtChars[pos+2] = rdsChar(byte(d >> 8))
			r.rtChars[pos+3] = rdsChar(byte(d))
		} else {
			r.rtChars[pos] = rdsChar(byte(d >> 8))
			r.rtChars[pos+1] = rdsChar(byte(d))
		}
		r.rtMask |= 1 << uint(segment)
		n := 0
		for seg := 0; seg < 16; seg++ {
			if r.rtMask&(1<<uint(seg)) == 0 {
				break
			}
			n += step
		}
		if n > 0 {
			text := string(r.rtChars[:n])
			if cut := strings.IndexByte(text, 13); cut >= 0 {
				text = text[:cut]
			}
			r.state.RadioText = strings.TrimRight(text, " ")
		}
	}
	if typ == 4 && version == "A" {
		mjd := int(b&3)<<15 | int(c>>1)
		hour := int(c&1)<<4 | int((d>>12)&15)
		minute := int((d >> 6) & 63)
		offset := int(d&31) * 30
		if d&(1<<5) != 0 {
			offset = -offset
		}
		if mjd > 10000 && hour < 24 && minute < 60 {
			// MJD epoch = UTC 1858-11-17 00:00; offset is local wall-time.
			utc := time.Date(1858, 11, 17, 0, 0, 0, 0, time.UTC).AddDate(0, 0, mjd).Add(time.Duration(hour*60+minute) * time.Minute)
			local := utc.Add(time.Duration(offset) * time.Minute)
			sign := "+"
			if offset < 0 {
				sign = "-"
			}
			r.state.CT = fmt.Sprintf("%s UTC%s%02d:%02d", local.Format("2006-01-02 15:04"), sign, int(math.Abs(float64(offset)))/60, int(math.Abs(float64(offset)))%60)
		}
	}
	r.state.LastGroup = kind
	r.state.Status = "CRC-синхронизация"
	if len(r.state.Recent) >= 12 {
		r.state.Recent = r.state.Recent[1:]
	}
	r.state.Recent = append(r.state.Recent, RDSGroupEvent{Type: kind, PI: r.state.PI, Data: fmt.Sprintf("%04X %04X %04X %04X", a, b, c, d)})
}

// RDS default G0 (EBU Latin), one character per transmitted octet. Segment
// offsets count characters, not the UTF-8 bytes needed to display them.
var rdsLatin = []rune("áàéèíìóòúùÑÇŞß¡Ĳ" +
	"âäêëîïôöûüñçşğıĳ" +
	"ªα©‰Ğěňőπ€£$←↑→↓" +
	"º¹²³±İńűµ¿÷°¼½¾§" +
	"ÁÀÉÈÍÌÓÒÚÙŘČŠŽĐĿ" +
	"ÂÄÊËÎÏÔÖÛÜřčšžđŀ" +
	"ÃÅÆŒŷÝÕØÞŊŔĆŚŹŦð" +
	"ãåæœŵýõøþŋŕćśźŧ ")

func rdsChar(x byte) rune {
	if x < 32 && x != 13 {
		return ' '
	}
	if x >= 128 {
		return rdsLatin[x-128]
	}
	switch x {
	case 0x24:
		return '¤'
	case 0x7f:
		return ' '
	}
	return rune(x)
}
func (r *RDSDecoder) addAF(code byte) {
	// Standard FM AF method A: codes 1..204 map to 87.6..107.9 MHz.
	if code < 1 || code > 204 {
		return
	}
	r.afSet[int(code)] = true
	keys := make([]int, 0, len(r.afSet))
	for k := range r.afSet {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	r.state.AF = r.state.AF[:0]
	for _, k := range keys {
		r.state.AF = append(r.state.AF, math.Round((87.5+float64(k)*.1)*10)/10)
	}
}
func (r *RDSDecoder) Snapshot() RDSSnapshot {
	s := r.state
	if s.GoodGroups > 0 {
		s.AgeMS = int64(float64(r.sampleIndex-r.lastGoodSample) * 1000 / r.fs)
	}
	s.AF = append([]float64(nil), s.AF...)
	s.Recent = append([]RDSGroupEvent(nil), s.Recent...)
	s.GroupCounts = make(map[string]uint64, len(r.state.GroupCounts))
	for k, v := range r.state.GroupCounts {
		s.GroupCounts[k] = v
	}
	total := s.GoodGroups + s.FailedGroups
	if total > 0 {
		s.CRCOKPercent = math.Round(10000*float64(s.GoodGroups)/float64(total)) / 100
	}
	return s
}
