package main

import (
	"math"
	"strconv"
	"strings"
	"testing"
)

func TestEmbeddedSelectiveFIR(t *testing.T) {
	var q []float64
	for _, line := range strings.Split(string(fmFIR), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "RX ") || strings.HasPrefix(line, "TX ") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) != 2 {
			t.Fatalf("invalid coefficient %q", line)
		}
		v, e := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
		if e != nil {
			t.Fatal(e)
		}
		q = append(q, v/32767)
	}
	if len(q) != 128 {
		t.Fatalf("FIR %d taps", len(q))
	}
	var dc float64
	for _, x := range q {
		dc += x
	}
	if math.Abs(dc-1) > 1e-5 {
		t.Fatalf("DC gain %.7f", dc)
	}
	for f := 0.0; f <= 135000; f += 2500 {
		if db := filterDB(q, f); math.Abs(db) > 0.12 {
			t.Fatalf("%.0f Hz passband %.2f dB", f, db)
		}
	}
	for f := 225000.0; f <= 768000; f += 2500 {
		if db := filterDB(q, f); db > -59 {
			t.Fatalf("%.0f Hz stopband %.2f dB", f, db)
		}
	}
}
func filterDB(q []float64, f float64) float64 {
	var re, im float64
	for n, v := range q {
		a := 2 * math.Pi * f * float64(n) / 3072000
		re += v * math.Cos(a)
		im -= v * math.Sin(a)
	}
	return 20 * math.Log10(math.Max(1e-12, math.Hypot(re, im)))
}
