package main

import (
	"encoding/binary"
	"math"
	"sync"
	"time"
)

const fftN = 2048
const histN = 64
const pilotN = 8192
const wideRFDecim = 4
const frameInterval = 31 * time.Millisecond

// All displayed values are digital DSP estimates, NOT calibrated broadcast measurements.
type Measurements struct {
	Minute               MinuteReading `json:"minute"`
	Instrument           *PLReading    `json:"instrument,omitempty"`
	detail               []byte        // optional signed MPX samples, excluded from status JSON
	Updated              string        `json:"updated"`
	FrameSeq             uint64        `json:"frame_seq"`
	DigitalPower         float64       `json:"power_dbfs"`
	DeviationPeak        float64       `json:"dev_peak_khz"`
	DeviationRMS         float64       `json:"dev_rms_khz"`
	ModulationPercent    float64       `json:"mod_percent"`
	PilotPercent         float64       `json:"pilot_percent"`
	RDSSubcarrierPercent float64       `json:"rds_subcarrier_percent"`
	RDSSignalState       string        `json:"rds_signal_state"`
	RDSPhaseDeg          *float64      `json:"rds_phase_deg"`
	RDS                  RDSSnapshot   `json:"rds"`
	StereoBalanceDB      float64       `json:"stereo_balance_db"`
	StereoCorrelation    float64       `json:"stereo_correlation"`
	StereoPresent        bool          `json:"stereo_present"`
	LeftRMSPercent       float64       `json:"left_rms_percent"`
	AudioLeftRMSDBFS     float64       `json:"audio_left_rms_dbfs"`
	AudioRightRMSDBFS    float64       `json:"audio_right_rms_dbfs"`
	AudioLeftPeakDBFS    float64       `json:"audio_left_peak_dbfs"`
	AudioRightPeakDBFS   float64       `json:"audio_right_peak_dbfs"`
	RightRMSPercent      float64       `json:"right_rms_percent"`
	StereoDiffPercent    float64       `json:"stereo_diff_percent"`
	StereoWidthDB        float64       `json:"stereo_width_db"`
	MonoRMSPercent       float64       `json:"mono_rms_percent"`
	AudioLeft            []float64     `json:"audio_left"`
	AudioRight           []float64     `json:"audio_right"`
	AudioDifference      []float64     `json:"audio_difference"`
	MPXAverage           []float64     `json:"mpx_average"`
	HistogramAverage     []float64     `json:"histogram_average"`
	PilotMin             float64       `json:"pilot_min"`
	PilotMax             float64       `json:"pilot_max"`
	PilotAverage         float64       `json:"pilot_average"`
	RateMSPS             float64       `json:"rate_msps"`
	RFSpectrum           []float64     `json:"rf_spectrum"`
	MPXSpectrum          []float64     `json:"mpx_spectrum"`
	Histogram            []float64     `json:"histogram"`
	Waveform             []float64     `json:"waveform"`
}

type DSP struct {
	minute      liveMinute
	reference   referenceHistory
	detailRing  [8192]int16
	detailCount uint64
	audit       *survey
	hwRF, hwMPX []float64

	mu                           sync.RWMutex
	fs                           float64
	rfDecim                      int
	down                         int
	step                         int
	sumI, sumQ                   float64
	prevI, prevQ                 float64
	prevOK                       bool
	dc                           float64
	rfPower, rfCount             float64
	sumDev2, totalDev            float64
	peakDev                      float64
	hist                         [histN]float64
	rfI, rfQ                     [fftN]float64
	rfStep                       int
	rfSumI, rfSumQ               float64
	pilotRefI, pilotRefQ         [pilotN]float64
	pilotWinSum                  float64
	pilotResponse, rdsResponse   float64
	pilotStep                    int
	pilotReal, pilotImag         float64
	pilotEMA                     float64
	pilotReady                   bool
	rfPtr                        int
	mpx                          [fftN]float64
	mpxPtr                       int
	wave                         [512]float64
	wavePtr                      int
	waveCount                    int
	count                        int64
	lastCount                    int64
	lastTime                     time.Time
	lastFrame                    time.Time
	frameSeq                     uint64
	fftWindow                    [fftN]float64
	latest                       Measurements
	stereo                       *StereoDSP
	mpxAvg                       [300]float64
	histAvg                      [histN]float64
	framesAveraged               int
	pilotMin, pilotMax, pilotSum float64
	pilotFrameCount              int
}

func NewDSP(fs float64) *DSP {
	down := int(math.Round(fs / 240000.0))
	if down < 1 {
		down = 1
	}
	rfDecim := wideRFDecim
	if fs < 1200000 {
		rfDecim = 1
	}
	d := &DSP{fs: fs, rfDecim: rfDecim, down: down, lastTime: time.Now(), lastFrame: time.Now(), stereo: NewStereoDSP(fs / float64(down))}
	// Restore L-R subcarrier amplitude lost in boxcar IQ averaging and in
	// the finite-difference FM discriminator (small-signal approximation).
	// 38 kHz sits far above mono's 0..15 kHz; without correction the
	// recovered stereo difference is about 7% too low at 768 kSPS.
	fStereo := 38000.0
	fsMPX := fs / float64(down)
	boxStereo := math.Sin(math.Pi*fStereo*float64(down)/fs) / (float64(down) * math.Sin(math.Pi*fStereo/fs))
	discStereo := math.Sin(math.Pi*fStereo/fsMPX) / (math.Pi * fStereo / fsMPX)
	if transfer := boxStereo * discStereo; transfer > .5 {
		d.stereo.diffGain = 1 / transfer
	}
	mpxFs := fs / float64(down)
	// Approximate gain correction for boxcar IQ decimation and the finite
	// difference FM discriminator at 19 kHz. Both are sinc responses.
	f := 19000.0
	boxGain := math.Sin(math.Pi*f*float64(down)/fs) / (float64(down) * math.Sin(math.Pi*f/fs))
	discGain := math.Sin(math.Pi*f/mpxFs) / (math.Pi * f / mpxFs)
	// The 57-kHz RDS band suffers more attenuation than the 19-kHz
	// pilot in the IQ boxcar and phase discriminator. Correct the
	// level meter using the response at the RDS band centre.
	rdsF := 57000.0
	rdsBox := math.Sin(math.Pi*rdsF*float64(down)/fs) / (float64(down) * math.Sin(math.Pi*rdsF/fs))
	rdsDisc := math.Sin(math.Pi*rdsF/mpxFs) / (math.Pi * rdsF / mpxFs)
	d.rdsResponse = math.Abs(rdsBox * rdsDisc)
	if d.rdsResponse < 0.1 {
		d.rdsResponse = 1
	}
	d.pilotResponse = math.Abs(boxGain * discGain)
	if d.pilotResponse < 0.1 {
		d.pilotResponse = 1
	}
	for n := 0; n < fftN; n++ {
		d.fftWindow[n] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(n)/float64(fftN-1))
	}
	for n := 0; n < pilotN; n++ {
		w := 0.5 - 0.5*math.Cos(2*math.Pi*float64(n)/float64(pilotN-1))
		a := 2 * math.Pi * 19000 * float64(n) / mpxFs
		d.pilotRefI[n] = w * math.Cos(a)
		d.pilotRefQ[n] = w * math.Sin(a)
		d.pilotWinSum += w
	}
	d.latest.RFSpectrum = make([]float64, 512)
	d.latest.MPXSpectrum = make([]float64, 300)
	d.latest.Histogram = make([]float64, histN)
	d.latest.Waveform = make([]float64, 512)
	return d
}
func (d *DSP) Process(raw []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	n := len(raw) / 4
	for j := 0; j < n; j++ {
		i := float64(int16(binary.LittleEndian.Uint16(raw[4*j:])))
		q := float64(int16(binary.LittleEndian.Uint16(raw[4*j+2:])))
		d.count++
		// Only every fourth IQ sample contributes to displayed RF power.
		// Decimate RF spectrum; 768-kSPS FIR mode uses full output span.
		// An analog RX BW of ~500 kHz limits distant adjacent-channel energy.
		d.rfSumI += i
		d.rfSumQ += q
		d.rfStep++
		if d.rfStep == d.rfDecim {
			ii, qq := d.rfSumI/float64(d.rfDecim), d.rfSumQ/float64(d.rfDecim)
			d.rfPower += ii*ii + qq*qq
			d.rfCount++
			d.rfI[d.rfPtr] = ii
			d.rfQ[d.rfPtr] = qq
			d.rfPtr = (d.rfPtr + 1) % fftN
			d.rfSumI = 0
			d.rfSumQ = 0
			d.rfStep = 0
		}
		d.sumI += i
		d.sumQ += q
		d.step++
		if d.step < d.down {
			continue
		}
		i = d.sumI / float64(d.down)
		q = d.sumQ / float64(d.down)
		d.sumI = 0
		d.sumQ = 0
		d.step = 0
		if d.prevOK {
			// Phase discriminator: angle(conj(previous)*current).
			// Downsampling is an approximate short boxcar FIR (no 12-bit clipping assumed).
			angle := math.Atan2(d.prevI*q-d.prevQ*i, d.prevI*i+d.prevQ*q)
			dev := angle * d.fs / (2 * math.Pi * float64(d.down))
			// Remove constant frequency offset on a ~100 ms time constant.
			d.dc += 0.00005 * (dev - d.dc)
			if d.audit != nil {
				d.audit.sample(dev, dev-d.dc)
			}
			d.detailSample(int16(math.Round(dev * (65536. / 256000))))
			if d.fs == mpxRate {
				d.minute.add(dev, dev-d.dc)
			}
			dev -= d.dc
			d.sumDev2 += dev * dev
			d.totalDev++
			abs := math.Abs(dev)
			if abs > d.peakDev {
				d.peakDev = abs
			}
			ix := int(abs / 2000)
			if ix >= histN {
				ix = histN - 1
			}
			d.hist[ix]++
			d.stereo.Feed(dev)
			if d.audit != nil && d.totalDev > 0 && int(d.totalDev)%16 == 0 {
				d.audit.phase(d.stereo.phaseI, d.stereo.phaseQ)
			}
			d.mpx[d.mpxPtr] = dev
			d.mpxPtr = (d.mpxPtr + 1) % fftN
			// Windowed, frequency-exact 19-kHz pilot detector.
			// Unlike selecting the largest FFT bin, this avoids bin scalloping.
			d.pilotReal += dev * d.pilotRefI[d.pilotStep]
			d.pilotImag += dev * d.pilotRefQ[d.pilotStep]
			d.pilotStep++
			if d.pilotStep == pilotN {
				amplitude := 2 * math.Hypot(d.pilotReal, d.pilotImag) / d.pilotWinSum
				percent := 100 * amplitude / (75000 * d.pilotResponse)
				if !d.pilotReady {
					d.pilotEMA = percent
					d.pilotReady = true
				} else {
					d.pilotEMA += 0.05 * (percent - d.pilotEMA)
				}
				d.pilotStep = 0
				d.pilotReal = 0
				d.pilotImag = 0
			}
			d.waveCount++
			if d.waveCount >= 8 {
				d.waveCount = 0
				d.wave[d.wavePtr] = dev / 1000
				d.wavePtr = (d.wavePtr + 1) % 512
			}
		}
		d.prevI = i
		d.prevQ = q
		d.prevOK = true
	}
	now := time.Now()
	if ((d.fs == 256000 && d.count-d.lastCount >= 8192) || (d.fs != 256000 && now.Sub(d.lastFrame) >= frameInterval)) && d.totalDev > 0 {
		d.frame(now)
		d.lastFrame = now
	}
}
func (d *DSP) frame(now time.Time) {
	d.frameSeq++
	power := -120.0
	if d.rfCount > 0 {
		power = 10 * math.Log10(math.Max(1e-12, d.rfPower/d.rfCount/(2048.0*2048.0)))
	}
	rms := math.Sqrt(d.sumDev2 / math.Max(1, d.totalDev))
	rf, mpx := d.hwRF, d.hwMPX
	if rf == nil {
		rf, mpx = d.softwareFFT()
	}
	// Maintain ghost traces and time-averaged pilot extrema in this tune session.
	if d.framesAveraged == 0 {
		for i, v := range mpx {
			d.mpxAvg[i] = v
		}
	}
	for i, v := range mpx {
		d.mpxAvg[i] = .90*d.mpxAvg[i] + .10*v
	}
	mpAvg := append([]float64(nil), d.mpxAvg[:]...)
	hist := make([]float64, histN)
	maxHist := 1.0
	for _, v := range d.hist {
		if v > maxHist {
			maxHist = v
		}
	}
	for j, v := range d.hist {
		hist[j] = 100 * v / maxHist
	}
	for i, v := range hist {
		if d.framesAveraged == 0 {
			d.histAvg[i] = v
		} else {
			d.histAvg[i] = .90*d.histAvg[i] + .10*v
		}
	}
	histAvg := append([]float64(nil), d.histAvg[:]...)
	d.framesAveraged++
	st := d.stereo.Snapshot(d.pilotEMA)
	if d.pilotReady {
		if d.pilotFrameCount == 0 || d.pilotEMA < d.pilotMin {
			d.pilotMin = d.pilotEMA
		}
		if d.pilotFrameCount == 0 || d.pilotEMA > d.pilotMax {
			d.pilotMax = d.pilotEMA
		}
		d.pilotSum += d.pilotEMA
		d.pilotFrameCount++
	}
	pilotAvg := 0.0
	if d.pilotFrameCount > 0 {
		pilotAvg = d.pilotSum / float64(d.pilotFrameCount)
	}
	wave := make([]float64, 512)
	for j := 0; j < 512; j++ {
		wave[j] = d.wave[(d.wavePtr+j)%512]
	}
	diff := now.Sub(d.lastTime).Seconds()
	measuredRate := 0.0
	if diff > 0 {
		measuredRate = float64(d.count-d.lastCount) / diff / 1e6
	}
	d.lastCount = d.count
	d.lastTime = now
	d.latest = Measurements{
		Minute:  d.minute.display,
		Updated: stationTime(now).Format(time.RFC3339Nano), FrameSeq: d.frameSeq, DigitalPower: round2(power), DeviationPeak: round2(d.peakDev / 1000),
		DeviationRMS: round2(rms / 1000), ModulationPercent: round2(rms / 75000 * 100),
		PilotPercent: round2(d.pilotEMA), RDSSubcarrierPercent: round2(st.RDSPercent / d.rdsResponse),
		RDSSignalState: st.RDSSignalState, RDSPhaseDeg: st.RDSPhaseDeg, RDS: st.RDS, StereoBalanceDB: st.BalanceDB, StereoCorrelation: st.Correlation,
		StereoPresent: st.StereoPresent, LeftRMSPercent: st.LeftRMSPct, RightRMSPercent: st.RightRMSPct,
		AudioLeftRMSDBFS: st.LeftRMSDBFS, AudioRightRMSDBFS: st.RightRMSDBFS,
		AudioLeftPeakDBFS: st.LeftPeakDBFS, AudioRightPeakDBFS: st.RightPeakDBFS,
		StereoDiffPercent: st.DiffRMSPct, StereoWidthDB: st.StereoWidthDB, MonoRMSPercent: st.MonoRMSPct, AudioLeft: st.Left, AudioRight: st.Right,
		AudioDifference: st.Difference, MPXAverage: mpAvg, HistogramAverage: histAvg,
		PilotMin: round2(d.pilotMin), PilotMax: round2(d.pilotMax), PilotAverage: round2(pilotAvg),
		RateMSPS: round2(measuredRate), RFSpectrum: rf, MPXSpectrum: mpx, Histogram: hist, Waveform: wave,
	}
	d.rfPower = 0
	d.rfCount = 0
	d.sumDev2 = 0
	d.totalDev = 0
	d.peakDev = 0
	for j := range d.hist {
		d.hist[j] = 0
	}
}
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func (d *DSP) Snapshot() Measurements {
	d.mu.RLock()
	defer d.mu.RUnlock()
	m := d.latest
	// Each frame replaces arrays, so snapshots stay immutable after returning.
	return m
}

func fft(re, im []float64) {
	n := len(re)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for j&bit != 0 {
			j ^= bit
			bit >>= 1
		}
		j ^= bit
		if i < j {
			re[i], re[j] = re[j], re[i]
			im[i], im[j] = im[j], im[i]
		}
	}
	for size := 2; size <= n; size *= 2 {
		angle := -2 * math.Pi / float64(size)
		wpr, wpi := math.Cos(angle), math.Sin(angle)
		for start := 0; start < n; start += size {
			wr, wi := 1.0, 0.0
			for j := 0; j < size/2; j++ {
				b := start + j + size/2
				a := start + j
				tr := wr*re[b] - wi*im[b]
				ti := wr*im[b] + wi*re[b]
				re[b] = re[a] - tr
				im[b] = im[a] - ti
				re[a] += tr
				im[a] += ti
				wr, wi = wr*wpr-wi*wpi, wr*wpi+wi*wpr
			}
		}
	}
}

// Convert a short, channelized capture into a full RF power spectrum.
func scanFFT(raw []byte) []float64 {
	re := make([]float64, fftN)
	im := make([]float64, fftN)
	if len(raw) < fftN*4 {
		return nil
	}
	for k := 0; k < fftN; k++ {
		win := .5 - .5*math.Cos(2*math.Pi*float64(k)/float64(fftN-1))
		re[k] = float64(int16(binary.LittleEndian.Uint16(raw[k*4:]))) * win
		im[k] = float64(int16(binary.LittleEndian.Uint16(raw[k*4+2:]))) * win
	}
	fft(re, im)
	values := make([]float64, fftN)
	for j := range values {
		values[j] = 20 * math.Log10(math.Max(1e-8, math.Hypot(re[j], im[j])/(float64(fftN)*2048*.5)))
	}
	return values
}

// TakeAudio drains interleaved signed 16-bit stereo samples since the
// last capture block, with sample rate fs/down/8.
func (d *DSP) TakeAudio() []byte {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.stereo.TakePCM()
}
func (d *DSP) AudioSampleRate() float64 {
	return d.fs / float64(d.down*stereoDecim)
}

func (d *DSP) softwareFFT() ([]float64, []float64) {
	rfI := make([]float64, fftN)
	rfQ := make([]float64, fftN)
	mpI := make([]float64, fftN)
	mpQ := make([]float64, fftN)
	for j := 0; j < fftN; j++ {
		pos := (d.rfPtr + j) % fftN
		win := d.fftWindow[j]
		rfI[j] = d.rfI[pos] * win
		rfQ[j] = d.rfQ[pos] * win
		mpI[j] = d.mpx[(d.mpxPtr+j)%fftN] * win
	}
	fft(rfI, rfQ)
	fft(mpI, mpQ)
	rf := make([]float64, 512)
	// Full -fs/2..+fs/2 RF spectrum, four FFT bins per plotted point.
	for k := 0; k < 512; k++ {
		pow := 0.0
		for h := 0; h < 4; h++ {
			index := (k*4 + h + fftN/2) % fftN
			v := math.Hypot(rfI[index], rfQ[index])
			if v > pow {
				pow = v
			}
		}
		rf[k] = 20 * math.Log10(math.Max(1e-8, pow/(float64(fftN)*2048*.5)))
	}
	mpx := make([]float64, 300)
	mpxFs := d.fs / float64(d.down)
	for k := 0; k < 300; k++ {
		target := 100000.0 * float64(k) / 299.0
		bin := int(target / mpxFs * float64(fftN))
		if bin < 1 {
			bin = 1
		}
		maxv := 0.0
		for j := bin - 1; j <= bin+1 && j < fftN/2; j++ {
			if j < 0 {
				continue
			}
			x := math.Hypot(mpI[j], mpQ[j])
			if x > maxv {
				maxv = x
			}
		}
		amplitude := 2 * maxv / float64(fftN) / .5
		mpx[k] = 20 * math.Log10(math.Max(1e-8, amplitude/75000))
	}
	return rf, mpx
}

// Access under State.mu. The hardware sends signed MPX before DC subtraction.
// The detailed FFT is optional and computed on the client.
func (d *DSP) detailSample(v int16) {
	d.detailRing[d.detailCount&8191] = v
	d.detailCount++
}
func (d *DSP) detailCopy() []byte {
	data := make([]byte, 16384)
	start := int(d.detailCount & 8191)
	for i := 0; i < 8192; i++ {
		binary.LittleEndian.PutUint16(data[i*2:], uint16(d.detailRing[(start+i)&8191]))
	}
	return data
}
