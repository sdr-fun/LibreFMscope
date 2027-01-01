package main

import (
	"encoding/json"
	dns "golang.org/x/net/dns/dnsmessage"
	"net"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNetworkBoot(t *testing.T) {
	dir := t.TempDir()
	fresh := chooseProfile(dir, "SD1")
	if fresh.Name != "fmscope" || fresh.Mode != "dhcp" || fresh.MAC == chooseProfile(dir, "SD2").MAC {
		t.Fatal(fresh)
	}
	if e := os.Mkdir(filepath.Join(dir, "archive"), 0755); e != nil {
		t.Fatal(e)
	}
	legacy := chooseProfile(dir, "SD1")
	if legacy.Address != directIP || legacy.Mode != "static" || legacy.MAC != legacyMAC {
		t.Fatal(legacy)
	}
	path := filepath.Join(dir, "network.json")
	if e := writeProfile(path, fresh); e != nil {
		t.Fatal(e)
	}
	if restored := chooseProfile(dir, "SD1"); restored != fresh {
		t.Fatal(restored)
	}
	for _, name := range []string{"", "-a", "foo-", "a.local", "xyz/", "999", "A B", "а", "x\nfoo", strings.Repeat("x", 64)} {
		c := netSettings{Mode: "dhcp", Name: name}
		if c.valid() {
			t.Fatal(c)
		}
	}
	for _, ip := range []string{"0.0.0.0", "127.0.0.1", "127.0.0.2", "::1", "192.168.9.0", "192.168.9.255", "224.0.0.1", "255.255.255.255", "1.2.3.333"} {
		c := netSettings{"a-2", "static", ip, 24}
		if c.valid() {
			t.Fatal(c)
		}
	}
}
func TestNetworkSave(t *testing.T) {
	dir := t.TempDir()
	p := chooseProfile(dir, "card")
	s := &State{}
	s.archive = newRecorder(filepath.Join(dir, "archive"))
	path := filepath.Join(dir, "network.json")
	ctl := s.networkAPI(path, p, true, make(chan os.Signal, 1))
	send := func(url, body, origin string, code int) string {
		r := httptest.NewRequest("POST", url, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		ctl(w, r)
		if w.Code != code {
			t.Fatalf("%d: %s", w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	url := "/api/network"
	cfg := `{"name":"Studio-1","mode":"static","address":"192.168.12.17","prefix":23}`
	send(url, cfg, "http://elsewhere.test", 403)
	send(url, `{"name":"bad.name","mode":"dhcp"}`, "", 400)
	send(url, strings.Replace(cfg, "23}", "32}", 1), "", 400)
	var status struct {
		Pending bool
		Active  netProfile
		Config  netSettings
	}
	if e := json.Unmarshal([]byte(send(url, cfg, "", 200)), &status); e != nil || !status.Pending || status.Active != p || status.Config.Name != "studio-1" {
		t.Fatal(e, status)
	}
	rebooted := chooseProfile(dir, "card")
	if rebooted.MAC != p.MAC || rebooted.netSettings != status.Config {
		t.Fatal(rebooted)
	}
	s.scanning = true
	send(url+"?reboot=1", "{}", "", 409)
	if s.installing || s.reboot.Load() {
		t.Fatal("unexpected restart")
	}
	send(url, `{"name":"fmscope","mode":"dhcp"}`, "", 200)
	if chooseProfile(dir, "card") != p {
		t.Fatal("did not return to DHCP")
	}
}

func mdnsQuery(name string, qtype dns.Type, qu bool) []byte {
	class := dns.ClassINET
	if qu {
		class |= 0x8000
	}
	msg := dns.Message{Header: dns.Header{ID: 42}, Questions: []dns.Question{{Name: dns.MustNewName(name), Class: class, Type: qtype}}}
	b, _ := msg.Pack()
	return b
}
func TestLocalName(t *testing.T) {
	id := identity{"studio-7", "192.168.50.97", legacyMAC}
	for _, legacy := range []bool{false, true} {
		for _, qu := range []bool{false, true} {
			b, uni := id.mdnsReply(mdnsQuery("STUDIO-7.local.", dns.TypeA, qu), legacy)
			var msg dns.Message
			if msg.Unpack(b) != nil || uni != (legacy || qu) || !msg.Authoritative || !msg.Response || len(msg.Answers) != 1 || msg.Answers[0].Body.(*dns.AResource).A != [4]byte{192, 168, 50, 97} || legacy != (msg.ID == 42) {
				t.Fatal(msg)
			}
			if echo, _ := id.mdnsReply(b, false); echo != nil {
				t.Fatal("replied to a response")
			}
		}
	}
	for _, q := range [][]byte{{1}, mdnsQuery("studio-7.local.", dns.TypeAAAA, false), mdnsQuery("another.local.", dns.TypeA, false)} {
		if b, _ := id.mdnsReply(q, false); b != nil {
			t.Fatal("unexpected reply")
		}
	}
}
func checkGuestName(t *testing.T, ip net.IP) {
	c, e := net.DialUDP("udp4", &net.UDPAddr{IP: ip}, &net.UDPAddr{IP: ip, Port: 5353})
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	if _, e = c.Write(mdnsQuery("fmscope.local.", dns.TypeA, false)); e != nil {
		t.Fatal(e)
	}
	var buf [1024]byte
	n, e := c.Read(buf[:])
	var m dns.Message
	if e != nil || m.Unpack(buf[:n]) != nil || len(m.Answers) != 1 || m.Answers[0].Body.(*dns.AResource).A != [4]byte(ip.To4()) {
		t.Fatal(e, m)
	}
	t.Log("mDNS on ARM", ip)
}

func TestCardNetwork(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "IP.txt")
	data := filepath.Join(dir, "data")
	os.Mkdir(data, 0755)
	saved := chooseProfile(data, "card")
	path := filepath.Join(data, "network.json")
	if writeProfile(path, saved) != nil {
		t.Fatal("save")
	}
	for _, input := range []string{"# test\n", "\xef\xbb\xbf\r\n", "not an ip", "0.0.0.0", "10.1.1.0/24", "127.0.0.1", "192.168.1.255", "192.168.1.22/33", "10.1.2.3\n10.2.3.4", strings.Repeat(" ", 4097)} {
		os.WriteFile(file, []byte(input), 0644)
		if p, mode := cardNetwork(saved, file); p != saved || mode == "active" {
			t.Fatal(input, mode, p)
		}
	}
	os.WriteFile(file, []byte("\xef\xbb\xbf# test\r\n  192.168.3.45  # note\r\n"), 0644)
	active, source := cardNetwork(saved, file)
	if source != "active" || active.Address != "192.168.3.45" || active.Prefix != 24 || active.Mode != "static" || active.MAC != saved.MAC {
		t.Fatal(active)
	}
	s := &State{}
	handler := s.networkAPI(path, active, true, nil)
	w := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/network", strings.NewReader(`{"name":"new-name","mode":"static","address":"192.168.3.45","prefix":24}`))
	req.Header.Set("Content-Type", "application/json")
	handler(w, req)
	after, ok := readProfile(path)
	if !ok || w.Code != 200 || after.Mode != "dhcp" || after.Name != "new-name" || !strings.Contains(w.Body.String(), `"ip_file":"active"`) {
		t.Fatal(after, w.Body.String())
	}
	os.WriteFile(file, []byte("dhcp"), 0644)
	if p, mode := cardNetwork(active, file); mode != "active" || p.Mode != "dhcp" || p.Prefix != 0 || p.Address != "" {
		t.Fatal(p)
	}
	os.WriteFile(file, []byte("10.55.6.13/16"), 0644)
	if p, mode := cardNetwork(active, file); mode != "active" || p.Prefix != 16 {
		t.Fatal(p)
	}
	os.Remove(file)
	if p, mode := cardNetwork(after, file); mode != "" || p != after {
		t.Fatal(p)
	}
}
