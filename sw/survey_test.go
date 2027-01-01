package main

import (
	"bytes"
	"fmt"
	"math"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestReportControl(t *testing.T) {
	s := &State{audio: NewAudioHub(), stationRecords: map[int]*StationRecord{}, center: 104.4, sampleRate: mpxRate, demo: true, streaming: true, dsp: NewDSP(mpxRate)}
	s.rx.settings = receiverSettings{Mode: "manual", DB: 20, Demo: true}
	s.dsp.latest.FrameSeq = 7
	s.audit.last = &survey{id: "previous", samples: 1}
	call := func(method, path, data string, status int) {
		t.Helper()
		w := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/report"+path, strings.NewReader(data))
		s.surveyAPI(w, req)
		if w.Code != status {
			t.Fatalf("%s %s: %d %s", method, data, w.Code, w.Body.String())
		}
	}
	start := func(seconds int, status int) {
		t.Helper()
		s.lastIQ = time.Now()
		call("POST", "", fmt.Sprintf("{\"seconds\":%d,\"freq\":104.4,\"offset\":420,\"now\":1798740000000}", seconds), status)
	}
	start(10, 400)
	s.scanning = true
	start(900, 409)
	s.scanning = false
	s.installing = true
	start(900, 409)
	s.installing = false
	start(900, 200)
	start(900, 409)
	call("DELETE", "?id=stale", "", 200)
	if s.audit.active == nil {
		t.Fatal("cancelled wrong job")
	}
	call("DELETE", "?id="+s.audit.active.id, "", 200)
	if s.audit.active != nil || s.dsp.audit != nil || s.dsp.stereo.meter != nil {
		t.Fatal("left a meter enabled")
	}
	start(3600, 200)
	s.overruns++
	s.auditFrame(Measurements{})
	if s.audit.active != nil || s.audit.last.id != "previous" || s.audit.message == "" {
		t.Fatal("overrun published a partial report")
	}
	start(60, 200)
	s.lastIQ = time.Now().Add(-2 * time.Second)
	call("GET", "", "", 200)
	if s.audit.active != nil {
		t.Fatal("stale capture")
	}
	start(900, 200)
	c := Controller{state: s}
	if e := c.tune(99.9); e != nil {
		t.Fatal(e)
	}
	if s.audit.active != nil || s.audit.last.id != "previous" || s.audit.message == "" {
		t.Fatal("retune failed to interrupt a report")
	}
}
func TestHourSurvey(t *testing.T) {
	// Exercise every MPX sample over an hour when explicitly requested.
	if testing.Short() || os.Getenv("HOUR_TEST") != "1" {
		t.Skip("Set HOUR_TEST=1 for all 921,600,000 samples")
	}
	a := &survey{duration: 3600, freq: 104.4, site: "Испытательный стенд", mode: "manual", start: time.Now(), demo: true}
	// Only the last minute has twice the amplitude.
	for sec := 0; sec < a.duration; sec++ {
		v := 19000 / math.Sqrt2
		if sec >= 3540 {
			v *= 2
		}
		for i := 0; i < mpxRate/2; i++ {
			a.sample(v, v)
			a.sample(-v, -v)
		}
		for j := 0; j < audioRate/2; j++ {
			a.program.audio(8500, -8500, a.duration)
			a.program.audio(-8500, 8500, a.duration)
		}
		a.frame(Measurements{DigitalPower: -25, AudioLeftRMSDBFS: -20, AudioRightRMSDBFS: -20})
	}
	if len(a.trace) != 3600 || a.samples != 921600000 || math.Abs(a.maxPower()-6.020599913) > 1e-5 || a.program.windows != 14400 || a.program.seconds != 3600 {
		t.Fatal(len(a.trace), a.samples, a.maxPower(), a.program.windows, a.program.seconds)
	}
	data, e := a.render()
	if e != nil || !bytes.HasPrefix(data, []byte("%PDF")) {
		t.Fatal(e)
	}
	t.Logf("Samples %d, FFT snapshots %d, last MPX %.5f, PDF %d bytes", a.samples, a.program.windows, a.maxPower(), len(data))
}
