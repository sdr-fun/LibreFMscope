package main

import (
	"math"
	"testing"
)

func TestProgramme(t *testing.T) {
	a := &survey{demo: true, profile: "auto", samples: mpxRate * 60, frames: 1800}
	for i := 0; i < audioRate; i++ {
		x := 75000 * math.Sin(float64(i)*2*math.Pi*1500/audioRate)
		a.program.audio(x, -x, 1)
	}
	if a.program.windows != 4 || math.Abs(level(a.program.bands[4]/4)+3.0103) > .001 {
		t.Fatal(a.program.bands)
	}
	check := func(s string) {
		t.Helper()
		if q := a.assess(); q.Grade != s {
			t.Fatal(q)
		}
	}
	check("10.0 / 10")
	a.profile = "stereo"
	check("8.0 / 10")
	a.pilotFrames = a.frames
	a.badPilot = a.frames
	check("9.0 / 10")
	a.badPilot = 0
	a.program.unbalanced = 1
	check("8.5 / 10")
	a.profile = "mono"
	check("10.0 / 10")
	a.over = a.samples / 100
	check("8.0 / 10")
	a.clips = 1
	check("Без оценки")
	a.clips = 0
	a.demo = false
	check("Без оценки")
	a.specCount = 13
	a.spectrum[384] = 1
	check("8.0 / 10")
	a.program.quietTotal = 1
	check("Без оценки")
}
