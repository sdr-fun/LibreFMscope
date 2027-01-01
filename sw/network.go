package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// A fresh card requests a lease. An existing installation keeps the old
// address and MAC, so a full update never silently moves it to another LAN.
const (
	directIP      = "10.0.9.126"
	legacyMAC     = "02:0a:00:09:00:7e"
	activeNetwork = "/run/network.json"
)

type netSettings struct {
	Name    string `json:"name"`
	Mode    string `json:"mode"`
	Address string `json:"address"`
	Prefix  int    `json:"prefix"`
}
type netProfile struct {
	netSettings
	MAC string `json:"mac"`
}

var hostLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func (s *netSettings) valid() bool {
	s.Name = strings.ToLower(strings.TrimSpace(s.Name))
	if !hostLabel.MatchString(s.Name) || !strings.ContainsAny(s.Name, "abcdefghijklmnopqrstuvwxyz") {
		return false
	}
	if s.Mode == "dhcp" {
		s.Address, s.Prefix = "", 0
		return true
	}
	ip, err := netip.ParseAddr(s.Address)
	if s.Mode != "static" || err != nil || !ip.Is4() || !ip.IsGlobalUnicast() || ip.As4()[0] == 0 || ip.As4()[0] >= 224 || s.Prefix < 1 || s.Prefix > 30 {
		return false
	}
	// Exclude the network and broadcast addresses of this prefix.
	mask := net.CIDRMask(s.Prefix, 32)
	v := net.IP(ip.AsSlice())
	base := v.Mask(mask)
	if v.Equal(base) {
		return false
	}
	for i := range mask {
		base[i] |= ^mask[i]
	}
	return !v.Equal(base)
}
func readProfile(path string) (p netProfile, ok bool) {
	b, e := os.ReadFile(path)
	if e != nil || json.Unmarshal(b, &p) != nil || !p.valid() {
		return p, false
	}
	mac, e := net.ParseMAC(p.MAC)
	return p, e == nil && len(mac) == 6 && mac[0]&3 == 2 && mac.String() == p.MAC
}
func writeProfile(path string, p netProfile) error {
	data, e := json.Marshal(p)
	if e != nil {
		return e
	}
	return storeFile(path, append(data, '\n'), false)
}
func chooseProfile(dir, identity string) netProfile {
	path := filepath.Join(dir, "network.json")
	if p, ok := readProfile(path); ok {
		return p
	}
	// previous-system is staged before the boot set changes. archive is
	// always created on old cards, even when SSH and recording are off.
	for _, name := range []string{"previous-system", "archive", "stations.json", "presets.json", "aoip.json", "ssh/host_ed25519", "reports", "network.json"} {
		if _, e := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(e) {
			return netProfile{netSettings{"fmscope", "static", directIP, 24}, legacyMAC}
		}
	}
	// Locally administered unicast. Never publish the SD's CID itself.
	h := sha256.Sum256([]byte("LibreFMscope/eth0/" + identity))
	h[0] = h[0]&0xfc | 2
	return netProfile{netSettings{Name: "fmscope", Mode: "dhcp"}, net.HardwareAddr(h[:6]).String()}
}

// Called once by /init, before it creates any directories used to detect
// upgrades. Only strictly validated fields are printed for shell read.
func bootNetwork() {
	b, _ := os.ReadFile("/sys/class/block/mmcblk0/device/cid")
	if len(b) == 0 {
		b, _ = os.ReadFile("/proc/sys/kernel/random/uuid")
	}
	p := chooseProfile("data", strings.TrimSpace(string(b)))
	if previous, ok := readProfile("data/network.json"); !ok || previous != p {
		if e := writeProfile("data/network.json", p); e != nil {
			log.Print(e)
		}
	}
	if e := writeProfile(activeNetwork, p); e != nil {
		log.Print(e)
	}
	addr := "-"
	if p.Mode == "static" {
		addr = fmt.Sprintf("%s/%d", p.Address, p.Prefix)
	}
	fmt.Println(p.Mode, p.Name, p.MAC, addr)
}

func ethernet() (*net.Interface, *net.IPNet) {
	nic, e := net.InterfaceByName("eth0")
	if e != nil {
		return nil, nil
	}
	addrs, _ := nic.Addrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil {
			return nic, n
		}
	}
	return nic, nil
}

func (s *State) networkAPI(path string, active netProfile, available bool, shutdown chan<- os.Signal) http.HandlerFunc {
	var lock sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		lock.Lock()
		defer lock.Unlock()
		w.Header().Set("Cache-Control", "no-store")
		saved, ok := readProfile(path)
		if !ok {
			saved = active
		}
		if r.Method == "POST" {
			if !available || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") || (r.Header.Get("Origin") != "" && validateWebSocketOrigin(r) != nil) {
				apiErr(w, 403, "HTTP 403")
				return
			}
			if r.URL.Query().Get("reboot") == "1" {
				if !ok || saved == active {
					apiErr(w, 409, "HTTP 409")
					return
				}
				if !s.prepareRestart(w) {
					return
				}
				s.reboot.Store(true)
				jsonReply(w, map[string]bool{"restarting": true})
				_ = http.NewResponseController(w).Flush()
				time.AfterFunc(750*time.Millisecond, func() { shutdown <- os.Interrupt })
				return
			}
			var cfg netSettings
			data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1024))
			if e != nil || json.Unmarshal(data, &cfg) != nil || !cfg.valid() {
				apiErr(w, 400, "Проверьте имя, IP и префикс")
				return
			}
			s.mu.RLock()
			defer s.mu.RUnlock()
			if s.installing {
				apiErr(w, 409, "HTTP 409")
				return
			}
			saved = netProfile{cfg, active.MAC}
			if e = writeProfile(path, saved); e != nil {
				apiErr(w, 500, "Ошибка записи на SD")
				return
			}
		} else if r.Method != "GET" {
			apiErr(w, 405, "GET / POST")
			return
		}
		addr := ""
		if _, n := ethernet(); n != nil {
			addr = n.String()
		}
		_, fallback := os.Stat("/run/direct-ip")
		jsonReply(w, map[string]any{"active": active, "config": saved.netSettings, "available": available, "pending": active != saved, "ip": addr, "direct": fallback == nil})
	}
}
