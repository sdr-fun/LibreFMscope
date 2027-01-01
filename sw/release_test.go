package main

import (
	"bytes"
	"math"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReceiverControl(t *testing.T) {
	dir := t.TempDir()
	rx := &receiver{phy: dir, settings: receiverSettings{Threshold: 5}}
	for key, val := range map[string]string{gainModeAttr: "manual\n", gainDBAttr: "42.000000 dB\n"} {
		if err := os.WriteFile(filepath.Join(dir, key), []byte(val), 0644); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		data string
		code int
	}{
		{`{"mode":"manual","db":74}`, 400}, {`{"mode":"manual","db":-2}`, 400}, {`{"threshold":1}`, 400},
		{`{"mode":"manual","db":37}`, 200}, {`{"threshold":3}`, 200}, {`{"mode":"slow_attack","db":37}`, 200},
	} {
		w := httptest.NewRecorder()
		rx.handle(w, httptest.NewRequest("POST", "/api/receiver", strings.NewReader(tc.data)))
		if w.Code != tc.code {
			t.Fatal(tc, w.Body.String())
		}
	}
	if rx.threshold() != 3 || rx.settings.Mode != "slow_attack" || rx.settings.DB != 37 {
		t.Fatal(rx.settings)
	}
}
func TestLocalFloor(t *testing.T) {
	p := make([]ScanPoint, 206)
	for i := range p {
		p[i] = ScanPoint{87.5 + float64(i)/10, -90}
	}
	p[0].Level = -81
	p[182].Level = -30
	p[184].Level = -84
	p[205].Level = -82
	if len(findStations(p, 48, 5)) != 4 || len(findStations(p, 48, 10)) != 1 {
		t.Fatal("threshold, adjacent or band edge")
	}
}
func TestChannelPower(t *testing.T) {
	bins := make([]uint32, 2048)
	rf := make([]float64, 768)
	for i := range bins {
		bins[i] = 900
	}
	channelPower(rf, bins)
	for i, v := range rf {
		if math.Abs(v-db(1600, fullScale)) > 1e-8 {
			t.Fatalf("bin %d %v", i, v)
		}
	}
	for i := range bins {
		bins[i] = 0
	}
	bins[1024] = 600
	bins[1023] = 150
	bins[1025] = 150
	channelPower(rf, bins)
	if math.Abs(rf[383]-rf[384]) > 1e-8 || math.Abs(rf[383]-db(300, fullScale)) > 1e-8 {
		t.Fatal(rf[383:385])
	}
}
func TestNewPI(t *testing.T) {
	r := NewRDSDecoder(16000)
	for i := 0; i < 4; i++ {
		r.parseGroup([4]uint16{0x1100, uint16(i), 0, 0x4141})
	}
	if r.Snapshot().PS != "AAAAAAAA" {
		t.Fatal("PS")
	}
	r.lastGoodSample = 100
	r.sampleIndex = 100 + 16000*6
	if r.Snapshot().AgeMS != 6000 {
		t.Fatal("age")
	}
	r.parseGroup([4]uint16{0x1101, 0, 0, 0x4242})
	if r.Snapshot().PS != "" || r.Snapshot().GoodGroups != 1 {
		t.Fatal(r.Snapshot())
	}
}
func TestSignedPackage(t *testing.T) {
	if os.Getenv("SIGNED_PACKAGE") == "" {
		t.Skip("requires signed build")
	}
	data, err := os.ReadFile(os.Getenv("SIGNED_PACKAGE"))
	if err != nil {
		t.Fatal(err)
	}
	code, v, err := verifiedRelease(data, appPublic, appRevision-1)
	app, e := os.ReadFile("../work/fmscope")
	if err != nil || e != nil || v != appRevision || !bytes.Equal(code, app) {
		t.Fatal(v, err, e)
	}
	if _, _, e = verifiedRelease(data, appPublic, appRevision); e == nil {
		t.Fatal("same version")
	}
	data[101] ^= 1
	if _, _, e = verifiedRelease(data, appPublic, appRevision-1); e == nil {
		t.Fatal("tampered package")
	}
}
func TestRecovery(t *testing.T) {
	dir := t.TempDir()
	s := &State{historyPath: filepath.Join(dir, "stations.json"), stationRecords: map[int]*StationRecord{891: {Freq: 89.1, Frames: 3}}}
	for i := 0; i < 2; i++ {
		if e := s.saveStationHistory(); e != nil {
			t.Fatal(e)
		}
	}
	s.stationRecords = make(map[int]*StationRecord)
	if e := os.WriteFile(s.historyPath, []byte("{"), 0644); e != nil {
		t.Fatal(e)
	}
	if e := s.loadStationHistory(); e != nil || s.stationRecords[891] == nil {
		t.Fatal(e)
	}
}
