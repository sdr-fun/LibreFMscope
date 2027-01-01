package main

import (
	"context"
	"math"
	"time"
)

const fullScale = 2048 * 32767.0 * 102400000 / (1 << 36) / 4

type hardware struct {
	mem   []byte
	clock *oscillator
}

func validFreq(f float64) bool { return f >= 87.5 && f <= 108 }
func stepFor(f float64) uint32 { return uint32(int64(math.Round((f - 97.75) * (1 << 32) / 30.72))) }
func (s *State) processor() *DSP {
	d := NewDSP(float64(s.sampleRate))
	if s.pl != nil {
		st := d.stereo
		st.rdsDecoder = NewRDSDecoder(16000)
		st.rdsMeter = NewRDSLevelMeter(16000)
		st.rdsMeter.gainCorrection = 1
		st.rdsEmaAlpha = 1 - math.Exp(-1/(16000*.08))
	}
	return d
}
func (p *StereoDSP) baseband(ri, rq float64) {
	p.rdsDecoder.Feed(ri, rq, p.phaseI, p.phaseQ)
	p.rdsMeter.Feed(ri, rq)
	p.rdsp2I += p.rdsEmaAlpha * (ri*ri - rq*rq - p.rdsp2I)
	p.rdsp2Q += p.rdsEmaAlpha * (2*ri*rq - p.rdsp2Q)
	p.rdsMeanPower += p.rdsEmaAlpha * (ri*ri + rq*rq - p.rdsMeanPower)
}

// The FPGA has already filtered sum, quadrature difference and both subcarriers.
// Input slices always begin and end on an entire 16-sample hardware packet.
func (d *DSP) block(words []uint32) {
	const hz = 256000. / 65536
	st := d.stereo
	var sum, ri float64
	for n, w := range words {
		d.detailSample(int16(w))
		v := float64(int16(w)) * hz
		d.dc += .00005 * (v - d.dc)
		if d.audit != nil {
			d.audit.sample(v, v-d.dc)
		}
		d.minute.add(v, v-d.dc)
		v -= d.dc
		d.sumDev2 += v * v
		d.totalDev++
		a := math.Abs(v)
		if a > d.peakDev {
			d.peakDev = a
		}
		k := int(a / 2000)
		if k >= histN {
			k = histN - 1
		}
		d.hist[k]++
		if n&7 == 0 {
			d.wave[d.wavePtr] = v / 1000
			d.wavePtr = (d.wavePtr + 1) & 511
		}
		x := float64(int16(w>>16)) * hz
		switch n & 15 {
		case 0, 4, 8, 12:
			sum = x - d.dc
		case 1, 5, 9, 13:
			st.audio(sum, 2*x*st.diffGain)
		case 6:
			st.phaseI = .5 * x
		case 7:
			st.phaseQ = .5 * x
			if d.audit != nil {
				d.audit.phase(st.phaseI, st.phaseQ)
			}
			val := 200 * math.Hypot(st.phaseI, st.phaseQ) / (75000 * d.pilotResponse)
			if !d.pilotReady {
				d.pilotReady = true
				d.pilotEMA = val
			} else {
				d.pilotEMA += .0008 * (val - d.pilotEMA)
			}
		case 14:
			ri = .5 * x
		case 15:
			st.baseband(ri, .5*x)
		}
	}
	d.count += int64(len(words)) * 120
}
func db(x, ref float64) float64 {
	if x <= 0 {
		return -120
	}
	return 10 * math.Log10(x/(ref*ref))
}
func (p *hardware) spectra() (wide, rf, mp []float64) {
	wide = make([]float64, 2735)
	rf = make([]float64, 768)
	mp = make([]float64, 300)
	for i := range wide {
		wide[i] = db(float64(p.get(0x8000+4*((i-1367)&4095))), 32768)
	}
	// A Hann FFT has ENBW 1.5 bins. Integrate 8/3 x 375 Hz bins
	// per column, dividing the shared edge bins in linear power.
	var bins [2048]uint32
	for i := range bins {
		bins[i] = p.get(0xc000 + 4*((1024+i)&2047))
	}
	channelPower(rf, bins[:])
	for k := range mp {
		var peak uint32
		for j := max(1, (k*800+149)/299-1); j <= ((k+1)*800+149)/299-1; j++ {
			v := p.get(0xe000 + 4*j)
			if v > peak {
				peak = v
			}
		}
		mp[k] = db(float64(peak), 75000*65536./256000/2)
	}
	return
}
func (s *State) band(w []float64) {
	pts := make([]ScanPoint, 206)
	for k := range pts {
		x := 1367 + int(math.Round(float64(k*100-10250)/7.5))
		v := -120.
		for j := max(0, x-6); j <= min(len(w)-1, x+6); j++ {
			if w[j] > v {
				v = w[j]
			}
		}
		if len(s.scanPoints) == 206 {
			v = .94*s.scanPoints[k].Level + .06*v
		}
		pts[k] = ScanPoint{87.5 + .1*float64(k), v}
	}
	s.scanPoints = pts
	s.wide = w
}
func (s *State) demoBand(seq uint64) {
	w := make([]float64, 2735)
	for j := range w {
		f := 97.75 + .0075*float64(j-1367)
		x := float64(j) + float64(seq)*.77
		val := -88 + 4*math.Sin(x*1.35) + 3*math.Cos(x*9.67)
		for k, c := range []float64{88.8, 90.3, 92.1, 94.7, 98.5, 100.8, 104.4, 107.9} {
			df := (f - c) / .064
			val += (46 + float64((k*13)%21) + 5*math.Sin(x*2.7)) * math.Exp(-df*df)
		}
		w[j] = val
	}
	s.mu.Lock()
	s.band(w)
	s.mu.Unlock()
}
func (s *State) receive(ctx context.Context) {
	p := s.pl
	var tail, gen, prevClip uint32
	var words [4096]uint32
	tick := time.NewTicker(4 * time.Millisecond)
	defer tick.Stop()
	time.Sleep(24 * time.Millisecond)
	tail = p.get(24) &^ 15
	p.set(20, 1)
	var next time.Time
	var epoch uint64
	var primed bool
	var trim uint32
	var hasRef bool
	var dc, de [2]float64
	for ctx.Err() == nil {
		now := <-tick.C
		head := p.get(24) &^ 15
		n := head - tail
		if n > 30000 {
			s.mu.Lock()
			s.overruns++
			s.abortSurvey("Переполнение буфера MPX. Повторите замер.")
			s.dsp = s.processor()
			s.settleSamples = 2048
			s.mu.Unlock()
			s.archive.lost()
			tail = head
			continue
		}
		if n == 0 {
			continue
		}
		for n > 0 {
			size := min(n, uint32(len(words)))
			for j := uint32(0); j < size; j++ {
				words[j] = p.get(0x20000 + 4*int((tail+j)&32767))
			}
			tail += size
			n -= size
			s.archive.audio(words[:size], &dc, &de)
			s.mu.Lock()
			d := s.dsp
			if s.settleSamples > 0 {
				s.settleSamples -= int64(size)
			} else {
				d.block(words[:size])
				s.audio.publish(d.stereo.TakePCM())
			}
			s.lastIQ = time.Now()
			s.iqChunks++
			s.iqSamples += uint64(size) * 120
			s.streaming = true
			s.mu.Unlock()
		}
		if now.Before(next) || p.get(20) == gen {
			continue
		}
		gen = p.get(20)
		wide, rf, mp := p.spectra()
		power := p.get(36)
		flags := p.get(4)
		clip := p.get(32)
		s.mu.Lock()
		s.band(wide)
		s.clips += uint64(clip - prevClip)
		prevClip = clip
		if flags&4 != 0 {
			s.streamError = "Переполнение FIFO АЦП"
		}
		d := s.dsp
		emit := primed && epoch == s.tuneEpoch && d.totalDev > 0
		if emit {
			d.hwRF = rf
			d.hwMPX = mp
			d.rfCount = 1
			d.rfPower = float64(power) * 2048 * 2048 / (fullScale * fullScale)
			d.mu.Lock()
			d.frame(time.Now())
			d.latest.Instrument = p.diagnostics()
			// Keep each carrier estimate on one oscillator setting and
			// reference epoch. Ignore the first mixed ADC second after a step.
			if v := d.latest.Instrument; v != nil && v.Trim != nil {
				valid := v.Ref != nil
				if trim != *v.Trim || hasRef != valid {
					d.minute.restartOffset()
					d.latest.Minute = d.minute.display
					d.reference = referenceHistory{}
					trim, hasRef = *v.Trim, valid
				}
			}
			window := d.latest.Minute
			window.Seconds = window.OffsetSeconds
			d.reference.observe(d.latest.Instrument, window, s.center)
			s.auditFrame(d.latest)
			d.mu.Unlock()
		}
		epoch = s.tuneEpoch
		primed = s.settleSamples <= 0
		s.mu.Unlock()
		p.set(20, 1)
		next = now.Add(29 * time.Millisecond)
		if emit {
			status := s.report()
			s.bus.push(status)
			s.recordMeasurements(status.Freq, status.Stats)
		}
	}
}

// A 375 Hz input bin consists of six 62.5 Hz units centered on its FFT frequency.
// A 1 kHz output column takes 16 units. Bin 0 straddles the Nyquist boundary.
func channelPower(rf []float64, bins []uint32) {
	for i := range rf {
		var sum float64
		for pos, end := i*16+3, (i+1)*16+3; pos < end; {
			next := min(end, (pos/6+1)*6)
			sum += float64(bins[(pos/6)%len(bins)]) * float64(next-pos)
			pos = next
		}
		rf[i] = db(sum/9, fullScale)
	}
}
