package main

import (
	"encoding/binary"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTimeConfiguration(t *testing.T) {
	for host, want := range map[string]bool{"time.cloudflare.com": true, "ntp.home": true, "192.168.10.5": true, "time server": false, "127.0.0.1": false, "240.1.1.1": false, "224.1.1.1": false, "10.0.1.321": false, "host:123": false, "localhost/": false, "-x": false} {
		c := timeConfig{Server: host}
		if c.valid() != want {
			t.Fatal(host)
		}
	}
	ts := newTimeService(t.TempDir()+"/time.json", false)
	if ts.config.Server != defaultNTP {
		t.Fatal(ts.config)
	}
	ts.enabled = true // test persistence without starting a network worker
	h := ts.handler(new(State))
	req := httptest.NewRequest("POST", "/api/time", strings.NewReader(`{"server":"192.168.1.12","gateway":"","dns":""}`))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h(w, req)
	if w.Code != 200 || newTimeService(ts.path, false).config.Server != "192.168.1.12" {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestTimeReply(t *testing.T) {
	sock, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer sock.Close()
	for i, year := range []int{2027, 2047, 2028, 2028, 2028, 2028, 2028} {
		stamp := time.Date(year, 6, 2, 12, 30, 0, 500000000, time.UTC)
		go func() {
			var p [48]byte
			n, from, e := sock.ReadFromUDP(p[:])
			if n != 48 || e != nil || p[0] != 0x23 {
				return
			}
			copy(p[24:32], p[40:])
			p[0], p[1] = 0x24, 2
			for _, pos := range []int{32, 40} {
				binary.BigEndian.PutUint32(p[pos:], uint32(stamp.Unix()+2208988800))
				binary.BigEndian.PutUint32(p[pos+4:], 1<<31)
			}
			switch i {
			case 2:
				p[0] |= 0xc0
			case 3:
				p[1] = 0
			case 4:
				p[24]++
			case 5:
				p[0] = 0x23
			case 6:
				n = 44
			}
			sock.WriteToUDP(p[:n], from)
		}()
		shift, e := ntpExchange(sock.LocalAddr().(*net.UDPAddr))
		if (e == nil) != (i < 2) {
			t.Fatal(i, e)
		}
		if e == nil && time.UnixMilli(time.Now().UnixMilli()+shift).Sub(stamp).Abs() > time.Second {
			t.Fatal(i, shift)
		}
	}
}
func TestTrackingDuringSurvey(t *testing.T) {
	c := mockClock(t)
	now := time.Now()
	c.apply(now, 2240, true)
	for i := 1; i <= 80; i++ {
		c.sample(now.Add(time.Duration(i)*time.Second), i, 30720000, true, i > 30)
	}
	if c.Phase != "stable" || c.Code != 2240 {
		t.Fatal(c.clockView)
	}
	for i := 81; i <= 100; i++ {
		c.sample(now.Add(time.Duration(i)*time.Second), i, 30720009, true, true)
	}
	if c.Phase != "paused" || c.Code != 2240 {
		t.Fatal(c.clockView)
	}
}
