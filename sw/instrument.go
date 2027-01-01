package main

// The carrier has its own integration window. MPX power and over-deviation
// statistics keep their independent one-minute window.
const carrierWindow = 120

// Live meters are based on every MPX sample, even with no browser connected.
// Keep whole seconds so reloading the page cannot restart the 60 s integration.
type liveMinute struct {
	bins                    [60]secondEnergy
	current                 secondEnergy
	samples, index, seconds int
	offsetN, offsetIndex    int
	offsets                 [carrierWindow]float64
	skipRaw                 bool
	display                 MinuteReading
}
type secondEnergy struct {
	sum, raw float64
	over     int
}
type MinuteReading struct {
	Seconds       int     `json:"seconds"`
	Power         float64 `json:"power"`
	Over          int     `json:"over"`
	OffsetHz      float64 `json:"offset_hz"`
	OffsetSeconds int     `json:"offset_seconds"`
}

// The mean of the signed discriminator before DC removal is relative to
// RX1. Only the AC part contributes to deviation and multiplex power.
// A DAC change invalidates only the carrier average, not the MPX meters.
func (m *liveMinute) restartOffset() {
	m.offsets = [carrierWindow]float64{}
	m.offsetIndex = 0
	m.current.raw = 0
	m.offsetN = 0
	m.skipRaw = true
	m.display.OffsetHz = 0
	m.display.OffsetSeconds = 0
}

func (m *liveMinute) add(raw, v float64) {
	m.current.raw += raw
	m.current.sum += v * v
	if v > 75000 || v < -75000 {
		m.current.over++
	}
	m.samples++
	if m.samples < mpxRate {
		return
	}
	if m.skipRaw {
		m.skipRaw = false
		m.current.raw = 0
	} else {
		m.offsetN = min(carrierWindow, m.offsetN+1)
		m.offsets[m.offsetIndex] = m.current.raw
		m.offsetIndex = (m.offsetIndex + 1) % carrierWindow
	}
	m.bins[m.index] = m.current
	m.current = secondEnergy{}
	m.index = (m.index + 1) % 60
	m.seconds = min(m.seconds+1, 60)
	m.samples = 0
	var acc secondEnergy
	for _, x := range m.bins {
		acc.sum += x.sum
		acc.over += x.over
	}
	for _, raw := range m.offsets {
		acc.raw += raw
	}
	m.display = MinuteReading{Seconds: m.seconds, Power: round2(level(2 * acc.sum / (float64(m.seconds) * mpxRate * 19000 * 19000))), Over: acc.over, OffsetHz: acc.raw / float64(max(1, m.offsetN)*mpxRate), OffsetSeconds: m.offsetN}
}

// Register extension 0x28..0x4c. Old PL returns zero for unknown addresses.
// Sequence reads bracket each snapshot to avoid mixing two gate intervals.
type PLReading struct {
	RefLocked   bool `json:"ref_locked"`
	refSeq      uint8
	RefWindows  int        `json:"ref_windows"`
	EstimatedHz *float64   `json:"offset_10mhz_hz,omitempty"`
	Window      uint32     `json:"window"`
	Peak        [2]float64 `json:"peak"`
	Over        [2]uint32  `json:"over"`
	RefLED      *bool      `json:"led_10mhz,omitempty"`
	Ref         *float64   `json:"ref_ppm"`
	PPS         *float64   `json:"pps_ppm"`
	Stamp       uint32     `json:"pps_stamp"`
	Trim        *uint32    `json:"trim"`
}

func (p *hardware) diagnostics() *PLReading {
	if len(p.mem) < 80 || p.get(40) != 0x464d0201 {
		return nil
	}
	r := &PLReading{}
	seq := p.get(44)
	peaks := p.get(48)
	counts := [2]uint32{p.get(52), p.get(56)}
	if seq != 0 && seq == p.get(44) {
		r.Window = seq
		r.Peak = [2]float64{round2(float64(peaks&65535) / 256), round2(float64(peaks>>16) / 256)}
		r.Over = counts
	}
	status := p.get(60)
	ref, pps, stamp := p.get(64), p.get(68), p.get(72)
	if status == p.get(60) {
		// Read 0x4c only on the extended register bank. "LED1" marks
		// bitstreams with the physical D10 output. Its gate is independent
		// of the tighter sample-rate plausibility check used for ppm.
		if p.get(76) == 0x4c454431 {
			valid := status&1 != 0
			r.RefLED = &valid
		}
		ppm := func(samples uint32) *float64 {
			v := (float64(samples) - 30720000) / 30.72
			if v > 1000 || v < -1000 {
				return nil
			}
			return &v
		}
		if status&1 != 0 {
			r.Ref = ppm(ref)
			r.RefLocked = p.clock != nil && r.Ref != nil && p.clock.locked.Load()
			r.refSeq = uint8(status >> 16)
		}
		if status&2 != 0 {
			r.PPS = ppm(pps)
			r.Stamp = stamp
		}
		if status&8 != 0 {
			v := (status >> 4) & 4095
			r.Trim = &v
		}
	}
	return r
}

// The PL counts RX pairs during each complete 10 MHz gate. Repeated polls
// (about 31/s) must never be treated as independent measurements.
type referenceHistory struct {
	ppm         [carrierWindow]float64
	next, count int
	seq         uint8
}

func (h *referenceHistory) observe(r *PLReading, minute MinuteReading, mhz float64) {
	if r == nil || r.Ref == nil {
		*h = referenceHistory{}
		return
	}
	if h.count == 0 || r.refSeq != h.seq {
		// Check the full reference history, not just adjacent samples.
		// Otherwise a slowly warming reference can pollute the mean for a minute.
		lo, hi := *r.Ref, *r.Ref
		for _, v := range h.ppm[:h.count] {
			lo = min(lo, v)
			hi = max(hi, v)
		}
		if h.count != 0 && (r.refSeq != h.seq+1 || hi-lo > 4.01/30.72) {
			*h = referenceHistory{}
		}
		h.seq = r.refSeq
		h.ppm[h.next] = *r.Ref
		h.next = (h.next + 1) % carrierWindow
		h.count = min(carrierWindow, h.count+1)
	}
	r.RefWindows = h.count
	if minute.Seconds < 10 || h.count < minute.Seconds {
		return
	}
	var ppm float64
	for j := 1; j <= minute.Seconds; j++ {
		ppm += h.ppm[(h.next+carrierWindow-j)%carrierWindow]
	}
	ppm /= float64(minute.Seconds)
	// Common RX LO and sample clock on Rev.5. If they run fast, the raw
	// observed offset runs low. Keep the uncorrected result for comparison.
	estimate := minute.OffsetHz + (mhz+minute.OffsetHz/1e6)*ppm
	r.EstimatedHz = &estimate
}
