package main

import "math"

// StereoDSP measures the broadcast MPX signal. These are on-air programme
// estimates; they are not a transmitter stereo separation test.
// No operation in Feed changes the AD9361 configuration.
const stereoFIRN = 321
const stereoDecim = 4

type StereoSnapshot struct {
	LeftRMSPct     float64
	RightRMSPct    float64
	LeftRMSDBFS    float64
	RightRMSDBFS   float64
	LeftPeakDBFS   float64
	RightPeakDBFS  float64
	DiffRMSPct     float64
	StereoWidthDB  float64
	MonoRMSPct     float64
	BalanceDB      float64
	Correlation    float64
	StereoPresent  bool
	RDSPercent     float64
	RDSSignalState string
	RDSPhaseDeg    *float64
	RDS            RDSSnapshot
	Left           []float64
	Right          []float64
	Difference     []float64
}

type StereoDSP struct {
	meter                                    *survey
	fs                                       float64
	c, s, cr, sr                             float64
	cw, sw, c3w, s3w                         float64
	phaseI, phaseQ, phaseAlpha               float64
	phaseTick                                int
	cos2phi, sin2phi                         float64
	rdsI, rdsQ, rdsp2I, rdsp2Q, rdsMeanPower float64
	rdsAlpha, rdsEmaAlpha                    float64
	taps                                     [stereoFIRN]float64
	sh, dh                                   [stereoFIRN]float64
	ptr, decim                               int
	left2, right2, diff2, mono2, cross       float64
	leftPeak, rightPeak                      float64
	samples                                  int
	leftWave, rightWave, diffWave            [256]float64
	audioPCM                                 []byte
	deemphL, deemphR                         float64
	deemphAlpha                              float64
	diffGain                                 float64
	rdsDecoder                               *RDSDecoder
	rdsMeter                                 *RDSLevelMeter
	rdsPresence                              RDSPresenceTracker
	wavePtr, waveTick                        int
}

func NewStereoDSP(fs float64) *StereoDSP {
	p := &StereoDSP{fs: fs, c: 1, cr: 1, audioPCM: make([]byte, 0, 4096), rdsDecoder: NewRDSDecoder(fs), rdsMeter: NewRDSLevelMeter(fs)}
	p.deemphAlpha = 1 - math.Exp(-1/(fs/float64(stereoDecim)*50e-6))
	p.diffGain = 1
	a := 2 * math.Pi * 19000 / fs
	p.cw, p.sw = math.Cos(a), math.Sin(a)
	a3 := 3 * a
	p.c3w, p.s3w = math.Cos(a3), math.Sin(a3)
	// ~110 Hz pilot filter, ~2 kHz lowpass on downconverted 57 kHz RDS.
	p.phaseAlpha = 1 - math.Exp(-2*math.Pi*110/fs)
	p.rdsAlpha = 1 - math.Exp(-2*math.Pi*2100/fs)
	p.rdsEmaAlpha = 1 - math.Exp(-1/(fs*.08))
	// 321-tap Blackman LPF: <0.2 dB attenuation at 15 kHz,
	// >75 dB rejection of the 19-kHz pilot at 256-kSPS MPX rate.
	// Decimate to 64-kSPS stereo PCM (FIR 768-kSPS I/Q configuration).
	// Symmetric convolution below halves the MAC count on the ARM CPU.
	fc := 16500.0 / fs
	sum := 0.0
	for n := 0; n < stereoFIRN; n++ {
		m := float64(n - (stereoFIRN-1)/2)
		h := 2 * fc
		if m != 0 {
			h = math.Sin(2*math.Pi*fc*m) / (math.Pi * m)
		}
		w := .42 - .5*math.Cos(2*math.Pi*float64(n)/float64(stereoFIRN-1)) + .08*math.Cos(4*math.Pi*float64(n)/float64(stereoFIRN-1))
		p.taps[n] = h * w
		sum += p.taps[n]
	}
	for n := range p.taps {
		p.taps[n] /= sum
	}
	return p
}

func (p *StereoDSP) Feed(mpx float64) {
	// Digital NCO. Rotate rather than calling sin/cos on every sample.
	c, s := p.c, p.s
	p.phaseI += p.phaseAlpha * (mpx*c - p.phaseI)
	p.phaseQ += p.phaseAlpha * (-mpx*s - p.phaseQ)
	p.phaseTick++
	if p.phaseTick >= 1024 {
		p.phaseTick = 0
		phi := math.Atan2(p.phaseQ, p.phaseI)
		p.cos2phi, p.sin2phi = math.Cos(2*phi), math.Sin(2*phi)
		// Prevent oscillator magnitude drift over multi-day operation.
		norm := math.Hypot(p.c, p.s)
		if norm > 0 {
			p.c /= norm
			p.s /= norm
		}
		norm = math.Hypot(p.cr, p.sr)
		if norm > 0 {
			p.cr /= norm
			p.sr /= norm
		}
	}
	c2 := c*c - s*s
	s2 := 2 * c * s
	// ITU-R BS.450-4, 2.2.2.5: the 38-kHz DSB-SC reference is
	// in quadrature with 2 x the pilot phase. With pilot cos(theta),
	// positive (L-R) uses -sin(2*theta), NOT cos(2*theta).
	// The previous in-phase reference suppressed the real stereo difference.
	diffCarrier := -(s2*p.cos2phi + c2*p.sin2phi)
	diff := 0.0
	if 2*math.Hypot(p.phaseI, p.phaseQ) > 1500 {
		diff = 2 * mpx * diffCarrier * p.diffGain
	}
	// Downconvert the biphase-modulated RDS sidebands around 57 kHz.
	ri := mpx * p.cr
	rq := -mpx * p.sr
	p.rdsI += p.rdsAlpha * (ri - p.rdsI)
	p.rdsQ += p.rdsAlpha * (rq - p.rdsQ)
	p.rdsDecoder.Feed(p.rdsI, p.rdsQ, p.phaseI, p.phaseQ)
	p.rdsMeter.Feed(p.rdsI, p.rdsQ)
	sqI := p.rdsI*p.rdsI - p.rdsQ*p.rdsQ
	sqQ := 2 * p.rdsI * p.rdsQ
	p.rdsp2I += p.rdsEmaAlpha * (sqI - p.rdsp2I)
	p.rdsp2Q += p.rdsEmaAlpha * (sqQ - p.rdsp2Q)
	p.rdsMeanPower += p.rdsEmaAlpha * (p.rdsI*p.rdsI + p.rdsQ*p.rdsQ - p.rdsMeanPower)

	p.sh[p.ptr] = mpx
	p.dh[p.ptr] = diff
	p.ptr++
	if p.ptr == stereoFIRN {
		p.ptr = 0
	}
	p.decim++
	if p.decim >= stereoDecim {
		p.decim = 0
		sm, df := 0.0, 0.0
		// Linear-phase taps are symmetric: pair oldest and newest samples.
		newest, oldest := p.ptr-1, p.ptr
		for k := 0; k < stereoFIRN/2; k++ {
			if newest < 0 {
				newest += stereoFIRN
			}
			if oldest >= stereoFIRN {
				oldest -= stereoFIRN
			}
			tap := p.taps[k]
			sm += tap * (p.sh[newest] + p.sh[oldest])
			df += tap * (p.dh[newest] + p.dh[oldest])
			newest--
			oldest++
		}
		mid := oldest
		if mid >= stereoFIRN {
			mid -= stereoFIRN
		}
		sm += p.taps[stereoFIRN/2] * p.sh[mid]
		df += p.taps[stereoFIRN/2] * p.dh[mid]
		p.audio(sm, df)
	}
	p.c, p.s = c*p.cw-s*p.sw, s*p.cw+c*p.sw
	rc, rs := p.cr, p.sr
	p.cr, p.sr = rc*p.c3w-rs*p.s3w, rs*p.c3w+rc*p.s3w
}

func (p *StereoDSP) Snapshot(pilotPercent float64) StereoSnapshot {
	n := math.Max(1, float64(p.samples))
	lr := math.Sqrt(p.left2 / n)
	rr := math.Sqrt(p.right2 / n)
	diff := math.Sqrt(p.diff2 / n)
	mono := math.Sqrt(p.mono2 / n)
	stereoWidth := -80.0
	if mono > 1 && diff > 1e-6 {
		stereoWidth = math.Max(-80, math.Min(40, 20*math.Log10(diff/mono)))
	}
	corr := 0.0
	if p.left2 > 1e-6 && p.right2 > 1e-6 {
		corr = math.Max(-1, math.Min(1, p.cross/math.Sqrt(p.left2*p.right2)))
	}
	bal := 0.0
	if lr > 1 && rr > 1 {
		bal = 20 * math.Log10(lr/rr)
	}
	out := StereoSnapshot{LeftRMSDBFS: audioDBFS(lr), RightRMSDBFS: audioDBFS(rr), LeftPeakDBFS: audioDBFS(p.leftPeak), RightPeakDBFS: audioDBFS(p.rightPeak), LeftRMSPct: round2(100 * math.Sqrt2 * lr / 75000), RightRMSPct: round2(100 * math.Sqrt2 * rr / 75000), DiffRMSPct: round2(100 * math.Sqrt2 * diff / 75000), MonoRMSPct: round2(100 * math.Sqrt2 * mono / 75000), StereoWidthDB: round2(stereoWidth), BalanceDB: round2(bal), Correlation: round2(corr), StereoPresent: pilotPercent > 2}
	// Suppressed-carrier BPSK: square a complex 57-kHz baseband before phase
	// averaging. Thus the result is inherently ambiguous by 180 degrees.
	coherence := math.Hypot(p.rdsp2I, p.rdsp2Q) / math.Max(1, p.rdsMeanPower)
	out.RDSPercent = round2(p.rdsMeter.Percent())
	if pilotPercent > 2 && out.RDSPercent > .35 && coherence > .20 {
		pilotPhase := math.Atan2(p.phaseQ, p.phaseI)
		phi := .5 * (math.Atan2(p.rdsp2Q, p.rdsp2I) - 6*pilotPhase)
		for phi > math.Pi/2 {
			phi -= math.Pi
		}
		for phi < -math.Pi/2 {
			phi += math.Pi
		}
		deg := round2(phi * 180 / math.Pi)
		out.RDSPhaseDeg = &deg
	}
	out.RDS = p.rdsDecoder.Snapshot()
	out.RDSSignalState = p.rdsPresence.Update(out.RDS.Synced && out.RDS.GoodGroups > 0)
	out.Left = make([]float64, len(p.leftWave))
	out.Right = make([]float64, len(p.leftWave))
	out.Difference = make([]float64, len(p.leftWave))
	for i := range p.leftWave {
		j := (p.wavePtr + i) % len(p.leftWave)
		out.Left[i] = p.leftWave[j]
		out.Right[i] = p.rightWave[j]
		out.Difference[i] = p.diffWave[j]
	}
	p.left2 = 0
	p.right2 = 0
	p.leftPeak = 0
	p.rightPeak = 0
	p.diff2 = 0
	p.mono2 = 0
	p.cross = 0
	p.samples = 0
	return out
}

// audioDBFS normalizes the *decoded audio* against a 75 kHz peak-deviation
// full-scale reference. 75kHz sine peak => 0 dBFS peak / -3.0103 dBFS RMS.
// This is NOT the AD936x RF ADC dBFS, and is not loudness (LUFS).
func audioDBFS(v float64) float64 {
	if v <= 0 || math.IsNaN(v) {
		return -120
	}
	return round2(math.Max(-120, 20*math.Log10(v/75000)))
}

// TakePCM returns the audio accumulated since the last I/Q block.
// Only call this under the receiver DSP mutex.
func (p *StereoDSP) TakePCM() []byte {
	if len(p.audioPCM) == 0 {
		return nil
	}
	data := p.audioPCM
	p.audioPCM = make([]byte, 0, 4096)
	return data
}

func encodePCM16(dst *[]byte, v float64) {
	if v > 1 {
		v = 1
	}
	if v < -1 {
		v = -1
	}
	q := int16(math.Round(v * 32767))
	*dst = append(*dst, byte(q), byte(uint16(q)>>8))
}

func (p *StereoDSP) audio(sm, df float64) {
	l, r := (sm+df)*.5, (sm-df)*.5
	// Playback only: 50 us European broadcast de-emphasis. Keep the
	// existing measurement levels unaltered (pre-deemphasis).
	p.deemphL += p.deemphAlpha * (l - p.deemphL)
	p.deemphR += p.deemphAlpha * (r - p.deemphR)
	if p.meter != nil {
		p.meter.program.audio(p.deemphL, p.deemphR, p.meter.duration)
	}
	encodePCM16(&p.audioPCM, p.deemphL/75000)
	encodePCM16(&p.audioPCM, p.deemphR/75000)
	p.left2 += l * l
	p.right2 += r * r
	if a := math.Abs(l); a > p.leftPeak {
		p.leftPeak = a
	}
	if a := math.Abs(r); a > p.rightPeak {
		p.rightPeak = a
	}
	p.diff2 += df * df
	p.mono2 += sm * sm
	p.cross += l * r
	p.samples++
	p.waveTick++
	if p.waveTick >= 6 {
		p.waveTick = 0
		p.leftWave[p.wavePtr] = l / 1000
		p.rightWave[p.wavePtr] = r / 1000
		p.diffWave[p.wavePtr] = df / 1000
		p.wavePtr = (p.wavePtr + 1) % len(p.leftWave)
	}
}
