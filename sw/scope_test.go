package main

import (
	"encoding/binary"
	"encoding/json"
	"encoding/xml"
	"math"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestSDP(t *testing.T) {
	id := identity{"studio", "192.168.22.73", legacyMAC}
	uuid, urlBase := id.uuid(), id.url()
	for _, st := range []string{"upnp:rootdevice", kind, uuid, "ssdp:all", "bogus"} {
		n := 1
		if st == "ssdp:all" {
			n = 3
		} else if st == "bogus" {
			n = 0
		}
		lines := id.ssdp(st, false)
		if len(lines) != n {
			t.Fatal(st)
		}
		for _, line := range lines {
			if !strings.Contains(line, "LOCATION: http://192.168.22.73/device.xml\r\n") || !strings.Contains(line, uuid) {
				t.Fatal(line)
			}
		}
	}
	w := httptest.NewRecorder()
	id.describe(w)
	var root struct {
		Label string `xml:"device>friendlyName"`
		URL   string `xml:"device>presentationURL"`
	}
	if xml.Unmarshal(w.Body.Bytes(), &root) != nil || root.Label != "LibreFMscope (studio)" || root.URL != urlBase {
		t.Fatal(root)
	}
}
func TestFrameProtocol(t *testing.T) {
	s := Status{Freq: 88.8, Wide: []float64{-120.5, -50.25}, Stats: Measurements{AudioLeft: []float64{-17.1}}}
	b := pack(s)
	if int(binary.LittleEndian.Uint32(b)) != len(b) {
		t.Fatal("length")
	}
	off := 8 + int(binary.LittleEndian.Uint32(b[4:]))
	var head Status
	if json.Unmarshal(b[8:off], &head) != nil || head.Freq != s.Freq || head.Wide != nil {
		t.Fatal("header")
	}
	if binary.LittleEndian.Uint16(b[off:]) != 2 || int16(binary.LittleEndian.Uint16(b[off+2:])) != -15424 {
		t.Fatal("signed Q8.7")
	}
}
func TestRTL(t *testing.T) {
	path := os.Getenv("RTL_VECTORS")
	if path == "" {
		t.Skip("Set RTL_VECTORS for Verilator tests")
	}
	levels := []byte{}
	for _, v := range demoRDSLevels() {
		levels = append(levels, byte(int8(v)))
	}
	if e := os.WriteFile(path+"/symbols.bin", levels, 0644); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"samples", "rdstest"} {
		raw, e := os.ReadFile(path + "/" + name + ".bin")
		if e != nil {
			if name == "rdstest" && os.IsNotExist(e) {
				t.Log("generated symbols for multiplex simulation")
				continue
			}
			t.Fatal(e)
		}
		s := &State{sampleRate: 256000, pl: &hardware{}}
		d := s.processor()
		var words [8192]uint32
		// Apply the same 24 ms settling interval as a live retune.
		for off := 6144 * 4; off+len(words)*4 <= len(raw); off += len(words) * 4 {
			for i := range words {
				words[i] = binary.LittleEndian.Uint32(raw[off+4*i:])
			}
			d.block(words[:])
			d.stereo.TakePCM()
			d.hwRF = make([]float64, 512)
			d.hwMPX = make([]float64, 300)
			d.frame(d.lastTime.Add(32 * time.Millisecond))
		}
		m := d.Snapshot()
		t.Logf("%s frame %d, pilot %.2f%% L %.2f dB R %.2f dB, PI %s PS %s CRC groups %d", name, m.FrameSeq, m.PilotPercent, m.AudioLeftRMSDBFS, m.AudioRightRMSDBFS, m.RDS.PI, m.RDS.PS, m.RDS.GoodGroups)
		if math.Abs(m.PilotPercent-9) > .3 {
			t.Fatal("pilot")
		}
		if name == "rdstest" && (!m.RDS.Synced || m.RDS.PI != "E123" || !strings.Contains(m.RDS.PS, "EUROPA+") || m.RDS.GoodGroups < 10) {
			t.Fatal("RDS")
		}
		if name == "samples" && math.Abs(m.StereoBalanceDB-3.17) > .3 {
			t.Fatal("L/R", m.StereoBalanceDB)
		}
	}
}
