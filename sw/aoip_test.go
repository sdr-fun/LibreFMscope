package main

import (
	"encoding/binary"
	"encoding/json"
	"math"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAoIPRateAndFilter(t *testing.T) {
	// Unequal tones identify swapped channels and image rejection. The second
	// pair verifies that out-of-band energy cannot fold back into the audio.
	for _, tones := range [][2]float64{{997, 15000}, {27000, 30000}} {
		var q pcmRing
		var sq [2]float64
		for k := 0; k < 200; k++ {
			var b []byte
			for j := 0; j < 320; j++ {
				for i, f := range tones {
					val := int16((12000 - 4000*float64(i)) * math.Sin(2*math.Pi*f*float64(320*k+j)/64000))
					b = binary.LittleEndian.AppendUint16(b, uint16(val))
				}
			}
			if q.add(b[:60]) || q.add(b[60:]) {
				t.Fatal("overflow")
			}
			var out [1440]byte
			q.fill(out[:])
			if q.available() != 0 {
				t.Fatal(q.available())
			}
			if k == 0 {
				continue
			}
			for j := 0; j < 240; j++ {
				for i := range tones {
					p := out[6*j+3*i:]
					x := float64(int32(uint32(p[0])<<24|uint32(p[1])<<16|uint32(p[2])<<8)) / 65536
					sq[i] += x * x
				}
			}
		}
		for i, f := range tones {
			gain := math.Sqrt(sq[i]*2/(199*240)) / (12000 - 4000*float64(i))
			t.Logf("%.0f Hz %.2f dB", f, 20*math.Log10(gain))
			if (f <= 15000 && math.Abs(gain-1) > .012) || (f > 24000 && gain > .001) {
				t.Fatal(gain)
			}
		}
	}
}
func TestAoIPCompat(t *testing.T) {
	ip := net.ParseIP(directIP)
	c := outputConfig{true, 9126, "LibreFMscope", 5}
	if !c.valid() || c.group().String() != "239.192.35.166" {
		t.Fatal(c)
	}
	sdp := c.sdp(ip, 12345)
	lw := c.livewire(ip, 6, 9)
	sap := sapMessage(ip, sdp, false)
	bye := sapMessage(ip, sdp, true)
	if len(lw) < 140 || !strings.Contains(string(lw), "PSNM") || bye[0] != 0x24 || sap[0] != 0x20 || string(bye[2:8]) != string(sap[2:8]) || strings.Contains(string(bye), "m=audio") {
		t.Fatal("metadata mismatch")
	}
	if dir := os.Getenv("E1_FIXTURES"); dir != "" {
		for name, data := range map[string][]byte{"lw": lw, "sdp": sdp, "sap": sap, "withdraw": bye} {
			if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
	c.Ptime = 1
	if c.livewire(ip, 1, 1) != nil || !strings.Contains(string(c.sdp(ip, 1)), "a=ptime:1\r\n") {
		t.Fatal("1ms")
	}
	for _, bad := range []outputConfig{{true, 0, "a", 1}, {true, 32768, "a", 5}, {true, 1, "\n", 5}, {true, 1, "a\r\nx", 1}, {true, 1, "a", 2}, {true, 5, "1234567890123456", 5}} {
		if bad.valid() {
			t.Fatal(bad)
		}
	}
	id := streamID{seq: 65535, stamp: 4294967290, ssrc: 0x10203040, marker: true}
	pkt := make([]byte, 12)
	id.header(pkt)
	if pkt[1] != 0xe0 || binary.BigEndian.Uint16(pkt[2:]) != 65535 || binary.BigEndian.Uint32(pkt[4:]) != id.stamp || binary.BigEndian.Uint32(pkt[8:]) != id.ssrc {
		t.Fatal(pkt)
	}
	if len(id.report(time.Now())) != 28 {
		t.Fatal("report")
	}
}
func TestAoIPConfig(t *testing.T) {
	dir := t.TempDir()
	o := newOutput(NewAudioHub(), true, dir)
	if o.running != nil || o.cfg.Enabled {
		t.Fatal("unexpected startup")
	}
	check := func(raw string, code int) {
		req := httptest.NewRequest("POST", "/api/aoip", strings.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		o.handle(w, req)
		if w.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	check(`{"enabled":false,"channel":99999,"name":"X","ptime":1}`, 400)
	c := outputConfig{false, 32767, "Студия 1", 5}
	raw, _ := json.Marshal(c)
	check(string(raw), 200)
	o = newOutput(o.hub, true, dir)
	if o.cfg != c || o.running != nil {
		t.Fatal(o.cfg)
	}
}
