package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRDSLatin(t *testing.T) {
	r := NewRDSDecoder(16000)
	r.parseGroup([4]uint16{0x6203, 0x2000, 0x7391, 0x7665})
	r.parseGroup([4]uint16{0x6203, 0x2001, 0x6c0d, 0x7878})
	if len(rdsLatin) != 128 || r.state.RadioText != "sävel" || rdsChar(0x97) != 'ö' {
		t.Fatal(r.state.RadioText)
	}
}
func TestLocalReports(t *testing.T) {
	a := &survey{demo: true, station: "FM Test", freq: 100, frames: 1875, pilotFrames: 1875, duration: 60, samples: mpxRate * 60, mode: "manual", start: time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC), trace: make([]secondStat, 60), pilot: 1875 * 6.75, pilotLow: 6.75, pilotHigh: 6.75}
	a.program.seconds = 60
	for _, lang := range []language{ru, en} {
		q := a.assessLang(lang)
		if q.Grade != "10.0 / 10" || q.Advisory != "" || lang == en && russianLabel.MatchString(q.Profile+q.Reason) {
			t.Fatal(q)
		}
		pdf, err := a.renderLang(lang)
		if err != nil || !bytes.Contains(pdf, []byte("https://t.me/Denisfk1985")) || !bytes.Contains(pdf, []byte("mailto:"+projectEmail)) {
			t.Fatal(err, "PDF contacts")
		}
		if path := os.Getenv("REPORT_PERFECT"); path != "" && lang == ru {
			if err := os.WriteFile(path, pdf, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	a.demo = false
	a.specCount = 6
	a.spectrum[384] = 1
	a.spectrum[184] = 2
	if q := a.assessLang(en); !strings.Contains(q.Advisory, "99.80 MHz") || q.Grade != "10.0 / 10" {
		t.Fatal(q)
	}
	a.spectrum[584] = 3
	if !strings.Contains(a.assess().Advisory, "100.20 МГц") {
		t.Fatal("right channel")
	}
	a.clips = 1
	if q := a.assessLang(en); q.Advisory != "" || russianLabel.MatchString(q.Grade+q.Reason) || strings.Contains(q.Grade, "/ 10") {
		t.Fatal(q)
	}
}
func TestOptionalMPX(t *testing.T) {
	d := &DSP{}
	for k := -5600; k < 4400; k++ {
		d.detailSample(int16(k))
	}
	detail := d.detailCopy()
	for i := 0; i < 8192; i++ {
		if int16(binary.LittleEndian.Uint16(detail[2*i:])) != int16(4400-8192+i) {
			t.Fatal(i)
		}
	}
	b := newFrames()
	regular, fine := make(chan []byte, 1), make(chan []byte, 1)
	b.clients[regular], b.clients[fine] = false, true
	st := Status{Stats: Measurements{Updated: "test", detail: detail}}
	b.push(st)
	small, large := <-regular, <-fine
	if !bytes.Equal(small, pack(st)) || len(large) != len(small)+16384 || int(binary.LittleEndian.Uint32(large)) != len(large) || !bytes.Equal(large[4:len(small)], small[4:]) || !bytes.Equal(large[len(small):], detail) {
		t.Fatal("mixed FFT streams")
	}
}
