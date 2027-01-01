package main

import (
	"bytes"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func TestReport(t *testing.T) {
	a := &survey{duration: 60, mode: "manual", gain: 22, station: strings.Repeat("Широкое радио ", 5), site: "Стрежевой", freq: 104.4, rfHigh: -140, peakL: -140, peakR: -140, pilotLow: 200, start: time.Date(2026, 12, 31, 23, 58, 8, 0, time.FixedZone("", 7*3600))}
	var seq [256]float64
	for i := range seq {
		seq[i] = 19000 * math.Sin(float64(i)*2*math.Pi/256)
	}
	for i := 0; i < 60*mpxRate; i++ {
		v := seq[i%256]
		a.sample(30+v, v)
	}
	if math.Abs(a.maxPower()) > 1e-7 || math.Abs(a.sumOffset/float64(a.samples)-30) > .01 || a.over != 0 || a.high != 19000 {
		t.Fatal(a.maxPower(), a.high, a.over)
	}
	a.duration = 61
	for i := 0; i < mpxRate; i++ {
		a.sample(76000, 76000)
	}
	if a.over != mpxRate || math.Abs(a.maxPower()-level((59.+32)/60)) > 1e-7 {
		t.Fatal(a.over, a.maxPower())
	}
	for i := 0; i < 16000; i++ {
		x := 1.5 * 2 * math.Pi * float64(i) / 16000
		a.phase(3000*math.Cos(x), 3000*math.Sin(x))
	}
	if a.phaseN != 99 || math.Abs(a.phaseSum/99-1.5) > 1e-5 {
		t.Fatal(a.phaseSum)
	}
	a.phaseN *= 900
	a.phaseSum *= 900
	a.duration = 900
	a.clips = 50
	m := Measurements{PilotPercent: 9.1, AudioLeftRMSDBFS: -20, AudioRightRMSDBFS: -24, DigitalPower: -34, RFSpectrum: make([]float64, 768)}
	for i := range m.RFSpectrum {
		m.RFSpectrum[i] = -34 - 20 - 62*(1-math.Exp(-math.Pow(float64(i-384)/88, 2))) - math.Sin(float64(i))*3
	}
	for i := 0; i < 900; i++ {
		a.frame(m)
		if i >= 61 {
			a.trace = append(a.trace, secondStat{peak: 50 + 20*math.Abs(math.Sin(float64(i)*.07))})
		}
	}
	b, err := a.render()
	if err != nil || !bytes.HasPrefix(b, []byte("%PDF")) {
		t.Fatal(err)
	}
	if path := os.Getenv("REPORT_EXAMPLE"); path != "" {
		if err = os.WriteFile(path, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
}
func TestRawCounts(t *testing.T) {
	a := &survey{duration: 60}
	for _, v := range []float64{-76000, 75000, -75000, 90000, 0} {
		a.sample(v, v)
	}
	if a.over != 2 || a.hist[75] != 2 || a.low != -76000 || a.high != 90000 {
		t.Fatal(a.over)
	}
	a.sample(-127500, -130000)
	a.sample(127499, 129999)
	if a.nearLimit != 1 {
		t.Fatal("check raw discriminator before DC removal")
	}
	if maskDB(200) != -80 || maskDB(300) != -100 {
		t.Fatal("spectral mask")
	}
}
