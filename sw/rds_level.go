package main

import "math"

// RDSLevelMeter is independent of the RDS bit decoder. It measures the
// *total sideband energy* around the suppressed 57 kHz carrier, rather than
// the instantaneous carrier amplitude (which is not meaningful for RDS).
//
// Input is complex 57-kHz baseband after the existing 2.1-kHz IIR stage.
// A 16:1 boxcar/decimator and a sharp 97-tap complex low-pass isolate
// +/- 2.4 kHz RDS sidebands from stereo audio ending near 53 kHz.
// Last two seconds of 20-ms power blocks are averaged in the linear domain.
// FIR coefficients are for 16 kSPS, 0..2.4 kHz flat, rejection >3.4 kHz.
const rdsMeterTaps = 97
const rdsMeterHistory = 100 // 100 * 20 ms = 2 seconds

var rdsMeterFIR = [rdsMeterTaps]float64{
	7.25688831439242e-06, 1.636046978008245e-05, 8.802278689055418e-06, -2.980789782768587e-05,
	-7.155177576102545e-05, -4.963623532804866e-05, 6.134608587867294e-05, 0.0001631634613139028,
	9.297314758129161e-05, -0.0001645630699409644, -0.0003493032952594676, -0.0001444579222852521,
	0.0003802902059444438, 0.0006493105777081016, 0.0001485727695864247, -0.0007989153187348166,
	-0.001084669387584281, -1.729679393557019e-05, 0.00152159746726129, 0.001631954353776849,
	-0.0003999961218941767, -0.002657496040819502, -0.002205032761552164, 0.001315177638540835,
	0.00429347276579118, 0.002623492963931907, -0.003001895493151844, -0.006465331280788328,
	-0.002587572679156813, 0.005790947226793483, 0.009128461889222091, 0.001646144336130871,
	-0.01008658105670604, -0.01214096350565151, 0.0008703438780711017, 0.01645752017200597,
	0.01526558526876307, -0.006061412680771565, -0.02597576437597425, -0.01819507603891309,
	0.01623943145992757, 0.04152644008681811, 0.0205983826189262, -0.03872238326788051,
	-0.07508724369958314, -0.0221786278662186, 0.1241879601594388, 0.2857910232615161,
	0.3560632631553416, 0.2857910232615161, 0.1241879601594388, -0.0221786278662186,
	-0.07508724369958314, -0.03872238326788051, 0.0205983826189262, 0.04152644008681811,
	0.01623943145992757, -0.01819507603891309, -0.02597576437597425, -0.006061412680771565,
	0.01526558526876307, 0.01645752017200597, 0.0008703438780711017, -0.01214096350565151,
	-0.01008658105670604, 0.001646144336130871, 0.009128461889222091, 0.005790947226793483,
	-0.002587572679156813, -0.006465331280788328, -0.003001895493151844, 0.002623492963931907,
	0.00429347276579118, 0.001315177638540835, -0.002205032761552164, -0.002657496040819502,
	-0.0003999961218941767, 0.001631954353776849, 0.00152159746726129, -1.729679393557019e-05,
	-0.001084669387584281, -0.0007989153187348166, 0.0001485727695864247, 0.0006493105777081016,
	0.0003802902059444438, -0.0001444579222852521, -0.0003493032952594676, -0.0001645630699409644,
	9.297314758129161e-05, 0.0001631634613139028, 6.134608587867294e-05, -4.963623532804866e-05,
	-7.155177576102545e-05, -2.980789782768587e-05, 8.802278689055418e-06, 1.636046978008245e-05,
	7.25688831439242e-06,
}

type RDSLevelMeter struct {
	decim                int
	decimCount           int
	decimSumI, decimSumQ float64
	firI, firQ           [rdsMeterTaps]float64
	firHead              int
	blockLen, blockN     int
	blockPower           float64
	history              [rdsMeterHistory]float64
	hNext, hFilled       int
	historySum           float64
	levelPower           float64
	// Correct the existing 2.1-kHz decoder IIR and the boxcar averager
	// near 1187.5 Hz, where the biphase RDS energy is concentrated.
	gainCorrection float64
}

func NewRDSLevelMeter(mpxFS float64) *RDSLevelMeter {
	decim := int(math.Round(mpxFS / 16000))
	if decim < 1 {
		decim = 1
	}
	p := &RDSLevelMeter{decim: decim}
	rate := mpxFS / float64(decim)
	p.blockLen = int(math.Round(rate / 50))
	if p.blockLen < 1 {
		p.blockLen = 1
	}
	f := 1187.5
	iirGain := 1 / math.Hypot(1, f/2100.0)
	boxGain := math.Sin(math.Pi*f*float64(decim)/mpxFS) / (float64(decim) * math.Sin(math.Pi*f/mpxFS))
	p.gainCorrection = 1 / (iirGain * boxGain)
	return p
}

// Ready reports whether the level meter has filled its entire two-second
// window. Before that, zero is not evidence that RDS is absent.
func (p *RDSLevelMeter) Ready() bool {
	return p.hFilled >= rdsMeterHistory
}

func (p *RDSLevelMeter) Feed(i, q float64) {
	p.decimSumI += i
	p.decimSumQ += q
	p.decimCount++
	if p.decimCount < p.decim {
		return
	}
	i = p.decimSumI / float64(p.decimCount)
	q = p.decimSumQ / float64(p.decimCount)
	p.decimSumI, p.decimSumQ, p.decimCount = 0, 0, 0
	p.firI[p.firHead], p.firQ[p.firHead] = i, q
	// Symmetric FIR: ~49 complex multiply-accumulates per 16-kHz sample.
	si, sq := 0.0, 0.0
	for k := 0; k < rdsMeterTaps/2; k++ {
		a := (p.firHead - k + rdsMeterTaps) % rdsMeterTaps
		b := (p.firHead - (rdsMeterTaps - 1 - k) + rdsMeterTaps) % rdsMeterTaps
		coef := rdsMeterFIR[k]
		si += coef * (p.firI[a] + p.firI[b])
		sq += coef * (p.firQ[a] + p.firQ[b])
	}
	mid := (p.firHead - rdsMeterTaps/2 + rdsMeterTaps) % rdsMeterTaps
	si += rdsMeterFIR[rdsMeterTaps/2] * p.firI[mid]
	sq += rdsMeterFIR[rdsMeterTaps/2] * p.firQ[mid]
	p.firHead = (p.firHead + 1) % rdsMeterTaps
	p.blockPower += si*si + sq*sq
	p.blockN++
	if p.blockN == p.blockLen {
		avg := p.blockPower / float64(p.blockN)
		p.historySum += avg - p.history[p.hNext]
		p.history[p.hNext] = avg
		p.hNext = (p.hNext + 1) % rdsMeterHistory
		if p.hFilled < rdsMeterHistory {
			p.hFilled++
		}
		p.levelPower = math.Max(0, p.historySum/float64(p.hFilled))
		p.blockN = 0
		p.blockPower = 0
	}
}

// Percent is an RMS-equivalent injected RDS sideband amplitude relative to
// +/-75 kHz deviation. It is NOT a calibrated peak RDS deviation measurement.
func (p *RDSLevelMeter) Percent() float64 {
	return 100 * (2 * math.Sqrt(p.levelPower) * p.gainCorrection) / 75000
}
