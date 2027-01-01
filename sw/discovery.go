package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

type identity struct{ host, ip, mac string }

func (id identity) url() string { return "http://" + id.ip + "/" }
func (id identity) uuid() string {
	return "uuid:c8fe36fe-b855-447e-97e6-" + strings.ReplaceAll(id.mac, ":", "")
}

const kind = "urn:schemas-upnp-org:device:Basic:1"

func description(w http.ResponseWriter, r *http.Request) {
	nic, n := ethernet()
	if n == nil {
		http.Error(w, "Waiting for IPv4", 503)
		return
	}
	profile, ok := readProfile(activeNetwork)
	if !ok {
		profile.Name = "fmscope"
	}
	identity{profile.Name, n.IP.String(), nic.HardwareAddr.String()}.describe(w)
}
func (id identity) describe(w http.ResponseWriter) {
	urlBase, uuid := id.url(), id.uuid()
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	fmt.Fprint(w, `<?xml version="1.0" encoding="utf-8"?>
<root xmlns="urn:schemas-upnp-org:device-1-0" xmlns:pnpx="http://schemas.microsoft.com/windows/pnpx/2005/11">
<specVersion><major>1</major><minor>0</minor></specVersion>
<URLBase>`+urlBase+`</URLBase><device><deviceType>`+kind+`</deviceType>
<friendlyName>LibreFMscope (`+id.host+`)</friendlyName><manufacturer>LibreFM</manufacturer>
<modelDescription>FM broadcast analyzer · LibreSDR Rev.5</modelDescription>
<modelName>FMscope</modelName><modelNumber>`+publicVersion+`</modelNumber>
<serialNumber>FSM1-`+strings.ReplaceAll(id.mac, ":", "")+`</serialNumber><UDN>`+uuid+`</UDN>
<pnpx:X_deviceCategory>Other</pnpx:X_deviceCategory>
<presentationURL>`+urlBase+`</presentationURL></device></root>`)
}
func (id identity) ssdp(target string, alive bool) []string {
	urlBase, uuid := id.url(), id.uuid()
	var msgs []string
	for _, nt := range []string{"upnp:rootdevice", uuid, kind} {
		if !alive && !strings.EqualFold(target, nt) && !strings.EqualFold(target, "ssdp:all") {
			continue
		}
		usn := uuid
		if nt != uuid {
			usn += "::" + nt
		}
		head := "HTTP/1.1 200 OK\r\nEXT:\r\nST: " + nt
		if alive {
			head = "NOTIFY * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nNTS: ssdp:alive\r\nNT: " + nt
		}
		msgs = append(msgs, head+"\r\nUSN: "+usn+"\r\nLOCATION: "+urlBase+"device.xml\r\nCACHE-CONTROL: max-age=1800\r\nSERVER: Linux/5.10 UPnP/1.0 LibreFMscope/"+publicVersion+"\r\n\r\n")
	}
	return msgs
}

var ssdpGroup = &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
var mdnsGroup = &net.UDPAddr{IP: net.IPv4(224, 0, 0, 251), Port: 5353}

// Rejoin both groups when the interface acquires a different prefix or
// address. A delayed DHCP offer may supersede the direct-cable address.
func watchEthernet(host string, output *audioOutput) {
	var last string
	var ss, md *net.UDPConn
	for ; ; time.Sleep(2 * time.Second) {
		nic, n := ethernet()
		current := ""
		if n != nil {
			current = n.String()
		}
		if current != last {
			if ss != nil {
				ss.Close()
				ss = nil
			}
			if md != nil {
				md.Close()
				md = nil
			}
			if output != nil {
				var ip net.IP
				if n != nil {
					ip = n.IP
				}
				output.rebind(ip)
			}
			last = current
		}
		if n == nil {
			continue
		}
		id := identity{host, n.IP.String(), nic.HardwareAddr.String()}
		var e error
		if ss == nil {
			ss, e = net.ListenMulticastUDP("udp4", nic, ssdpGroup)
			if e == nil {
				go id.serveSSDP(ss, n)
			} else {
				log.Print(e)
			}
		}
		if md == nil {
			md, e = net.ListenMulticastUDP("udp4", nic, mdnsGroup)
			if e == nil {
				go id.serveMDNS(md, n)
			} else {
				log.Print(e)
			}
		}
	}
}
func (id identity) serveSSDP(c *net.UDPConn, n *net.IPNet) {
	var buf [2048]byte
	for tries := 0; ; tries++ {
		for _, pkt := range id.ssdp("", true) {
			_, _ = c.WriteToUDP([]byte(pkt), ssdpGroup)
		}
		gap := 300 * time.Second
		if tries < 3 {
			gap = 5 * time.Second
		}
		_ = c.SetReadDeadline(time.Now().Add(gap))
		for {
			size, addr, err := c.ReadFromUDP(buf[:])
			if err != nil {
				if t, ok := err.(net.Error); ok && t.Timeout() {
					break
				}
				return
			}
			if !n.Contains(addr.IP) {
				continue
			}
			msg := string(buf[:size])
			if !strings.HasPrefix(msg, "M-SEARCH * HTTP/1.1") || !strings.Contains(strings.ToLower(msg), "ssdp:discover") {
				continue
			}
			for _, line := range strings.Split(msg, "\r\n") {
				name, val, ok := strings.Cut(line, ":")
				if !ok || !strings.EqualFold(name, "ST") {
					continue
				}
				for _, pkt := range id.ssdp(strings.TrimSpace(val), false) {
					_, _ = c.WriteToUDP([]byte(pkt), addr)
				}
				break
			}
		}
	}
}
