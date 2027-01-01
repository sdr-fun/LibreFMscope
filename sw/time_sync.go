package main

// Wall time for the analyzer only. Never step the Linux clock, the RTP
// scheduler, the sample counter or the 10 MHz control loop.
import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const defaultNTP = "time.cloudflare.com"

var syncedTime atomic.Bool

type timeConfig struct {
	Server  string `json:"server"`
	Gateway string `json:"gateway"`
	DNS     string `json:"dns"`
}

func validTimeIP(a netip.Addr) bool {
	return a.Is4() && a.IsGlobalUnicast() && a.As4()[0] != 0 && a.As4()[0] < 224
}

func (cfg *timeConfig) valid() bool {
	cfg.Server = strings.ToLower(strings.TrimSpace(cfg.Server))
	cfg.Gateway = strings.TrimSpace(cfg.Gateway)
	cfg.DNS = strings.TrimSpace(cfg.DNS)
	for _, v := range []string{cfg.Gateway, cfg.DNS} {
		if v != "" {
			if a, e := netip.ParseAddr(v); e != nil || !validTimeIP(a) {
				return false
			}
		}
	}
	if a, e := netip.ParseAddr(cfg.Server); e == nil {
		return validTimeIP(a)
	}
	if len(cfg.Server) > 253 || !strings.ContainsAny(cfg.Server, "abcdefghijklmnopqrstuvwxyz") {
		return false
	}
	for _, part := range strings.Split(cfg.Server, ".") {
		if !hostLabel.MatchString(part) {
			return false
		}
	}
	return true
}

// Decode the era around 2036 even on boards which boot at the Unix epoch.
func ntpDate(b []byte) time.Time {
	sec := int64(binary.BigEndian.Uint32(b)) - 2208988800
	if sec < 1704067200 {
		sec += 1 << 32
	}
	ns := (uint64(binary.BigEndian.Uint32(b[4:])) * 1e9) >> 32
	return time.Unix(sec, int64(ns))
}

// Single unicast SNTP exchange. T1 is a random cookie since local UTC is
// initially unknown. T4-T1 is measured with the Go monotonic clock.
func ntpExchange(peer *net.UDPAddr) (int64, error) {
	c, e := net.DialUDP("udp4", nil, peer)
	if e != nil {
		return 0, e
	}
	defer c.Close()
	var q [48]byte
	q[0] = 0x23
	if _, e = rand.Read(q[40:]); e != nil {
		return 0, e
	}
	start := time.Now()
	if e = c.SetDeadline(start.Add(2500 * time.Millisecond)); e != nil {
		return 0, e
	}
	if _, e = c.Write(q[:]); e != nil {
		return 0, e
	}
	var reply [512]byte
	n, e := c.Read(reply[:])
	end := time.Now()
	if e != nil {
		return 0, e
	}
	v := (reply[0] >> 3) & 7
	if n < 48 || reply[0]&7 != 4 || (v != 3 && v != 4) || reply[0]>>6 == 3 || reply[1] < 1 || reply[1] > 15 ||
		string(reply[24:32]) != string(q[40:]) || binary.BigEndian.Uint64(reply[32:]) == 0 || binary.BigEndian.Uint64(reply[40:]) == 0 {
		return 0, errors.New("invalid NTP reply")
	}
	rx, tx := ntpDate(reply[32:]), ntpDate(reply[40:])
	delay := end.Sub(start) - tx.Sub(rx)
	if tx.Before(rx) || delay < -time.Millisecond || delay > time.Second || tx.Year() > 2099 {
		return 0, errors.New("invalid NTP time")
	}
	return tx.Add(max(delay, 0)/2).UnixMilli() - end.UnixMilli(), nil
}

func onLAN(ip netip.Addr, lan *net.IPNet) bool {
	if lan == nil || !validTimeIP(ip) || !lan.Contains(ip.AsSlice()) || lan.IP.Equal(ip.AsSlice()) {
		return false
	}
	n, _ := lan.Mask.Size()
	host := netSettings{Name: "clock", Mode: "static", Address: ip.String(), Prefix: n}
	return host.valid()
}

// Never install a default route on a direct cable or a static radio LAN.
// A manually specified gateway serves only the single remote NTP/DNS host.
func timeRoute(ip netip.Addr, lan *net.IPNet, gateway string) (func(), bool) {
	if lan == nil || !validTimeIP(ip) {
		return nil, false
	}
	if lan.Contains(ip.AsSlice()) {
		return func() {}, onLAN(ip, lan)
	}
	if _, e := os.Stat("/run/lease"); e == nil {
		return func() {}, true
	}
	gw, e := netip.ParseAddr(gateway)
	if e != nil || !onLAN(gw, lan) {
		return nil, false
	}
	route := func(action string) error {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		return exec.CommandContext(ctx, "/bin/ip", "route", action, ip.String()+"/32", "via", gateway, "dev", "eth0").Run()
	}
	if route("add") != nil {
		return nil, false
	}
	return func() { _ = route("del") }, true
}

func (cfg timeConfig) serverIP(lan *net.IPNet, attempt int) (netip.Addr, string) {
	if ip, e := netip.ParseAddr(cfg.Server); e == nil {
		return ip, ""
	}
	// The default also works on minimal images with no resolver.
	if cfg.Server == defaultNTP {
		return netip.MustParseAddr([]string{"162.159.200.1", "162.159.200.123"}[attempt%2]), ""
	}
	servers := cfg.DNS
	if servers == "" {
		b, _ := os.ReadFile("/run/dhcp-dns")
		servers = string(b)
	}
	for _, s := range strings.Fields(servers) {
		ip, e := netip.ParseAddr(s)
		if e != nil {
			continue
		}
		done, ok := timeRoute(ip, lan, cfg.Gateway)
		if !ok {
			continue
		}
		resolver := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, ip.String()+":53")
		}}
		ctx, cancel := context.WithTimeout(context.Background(), 2500*time.Millisecond)
		addrs, err := resolver.LookupNetIP(ctx, "ip4", cfg.Server+".")
		cancel()
		done()
		if err == nil {
			for _, a := range addrs {
				a = a.Unmap()
				if validTimeIP(a) {
					return a, ""
				}
			}
		}
		break
	}
	return netip.Addr{}, "dns"
}

func (cfg timeConfig) sample(attempt int) (int64, string) {
	_, lan := ethernet()
	if lan == nil {
		return 0, "network"
	}
	ip, reason := cfg.serverIP(lan, attempt)
	if reason != "" {
		return 0, reason
	}
	done, ok := timeRoute(ip, lan, cfg.Gateway)
	if !ok {
		return 0, "route"
	}
	defer done()
	delta, e := ntpExchange(&net.UDPAddr{IP: ip.AsSlice(), Port: 123})
	if e != nil {
		return 0, "reply"
	}
	return delta, ""
}

type timeService struct {
	mu                  sync.Mutex
	config              timeConfig
	path                string
	enabled, busy       bool
	wake                chan struct{}
	lastTry             time.Time
	lastSync            int64
	lastServer, problem string
	attempt             int
}

func newTimeService(path string, enabled bool) *timeService {
	ts := &timeService{path: path, enabled: enabled, wake: make(chan struct{}, 1)}
	b, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(b, &ts.config) != nil || !ts.config.valid() {
		ts.config = timeConfig{Server: defaultNTP}
	}
	if enabled {
		go ts.run()
	}
	return ts
}

func (ts *timeService) run() {
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-timer.C:
		case <-ts.wake:
		}
		ts.mu.Lock()
		cfg, attempt := ts.config, ts.attempt
		ts.busy = true
		ts.lastTry = time.Now()
		ts.mu.Unlock()

		shift, problem := cfg.sample(attempt)
		ts.mu.Lock()
		ts.busy = false
		ts.problem = problem
		interval := 30 * time.Minute
		if problem == "" {
			clockShift.Store(shift)
			syncedTime.Store(true)
			ts.lastSync = stationTime(time.Now()).UnixMilli()
			ts.lastServer = cfg.Server
			ts.attempt = 0
		} else {
			interval = min(time.Minute<<min(attempt, 3), 5*time.Minute)
			ts.attempt++
		}
		ts.mu.Unlock()
		timer.Reset(interval)
	}
}

func (ts *timeService) handler(s *State) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if r.Method == http.MethodPost {
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || (r.Header.Get("Origin") != "" && validateWebSocketOrigin(r) != nil) {
				apiErr(w, 403, "HTTP 403")
				return
			}
			var cfg timeConfig
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 768))
			d.DisallowUnknownFields()
			if d.Decode(&cfg) != nil || !cfg.valid() {
				apiErr(w, 400, "Invalid NTP server, DNS or gateway")
				return
			}
			s.settingsLock.Lock()
			defer s.settingsLock.Unlock()
			s.mu.RLock()
			blocked := s.installing || !ts.enabled
			s.mu.RUnlock()
			if blocked {
				apiErr(w, 409, "Time settings unavailable")
				return
			}
			ts.mu.Lock()
			if ts.busy || len(ts.wake) > 0 || (cfg == ts.config && time.Since(ts.lastTry) < 15*time.Second) {
				ts.mu.Unlock()
				apiErr(w, 429, "Please retry in 15 s")
				return
			}
			if ts.config != cfg {
				data, _ := json.Marshal(cfg)
				if storeFile(ts.path, append(data, '\n'), false) != nil {
					ts.mu.Unlock()
					apiErr(w, 500, "Cannot save time settings")
					return
				}
				ts.config = cfg
				ts.attempt = 0
			}
			ts.busy = true
			ts.problem = ""
			ts.wake <- struct{}{}
			ts.mu.Unlock()
		} else if r.Method != http.MethodGet {
			apiErr(w, 405, "GET or POST")
			return
		}
		ts.mu.Lock()
		defer ts.mu.Unlock()
		source := "none"
		now := stationTime(time.Now())
		if ts.lastSync != 0 {
			source = "ntp"
			if ts.problem != "" || ts.config.Server != ts.lastServer || now.UnixMilli()-ts.lastSync > 3600000 {
				source = "hold"
			}
		} else if clockShift.Load() != 0 {
			source = "browser"
		} else if now.Year() >= 2024 {
			source = "system"
		}
		jsonReply(w, map[string]any{"enabled": ts.enabled, "config": ts.config, "source": source, "now_ms": now.UnixMilli(), "last_sync": ts.lastSync, "last_server": ts.lastServer, "syncing": ts.busy, "error": ts.problem})
	}
}
