package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"time"
)

const nodeIP = "10.0.9.126"
const urlBase = "http://" + nodeIP + "/"
const uuid = "uuid:c8fe36fe-b855-447e-97e6-020a0009007e"
const kind = "urn:schemas-upnp-org:device:Basic:1"

func description(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	fmt.Fprint(w, `<?xml version="1.0" encoding="utf-8"?>
<root xmlns="urn:schemas-upnp-org:device-1-0" xmlns:pnpx="http://schemas.microsoft.com/windows/pnpx/2005/11">
<specVersion><major>1</major><minor>0</minor></specVersion>
<URLBase>`+urlBase+`</URLBase><device><deviceType>`+kind+`</deviceType>
<friendlyName>LibreFMscope</friendlyName><manufacturer>LibreFM</manufacturer>
<modelDescription>FM broadcast analyzer · LibreSDR Rev.5</modelDescription>
<modelName>FMscope</modelName><modelNumber>0.9.0-beta.9</modelNumber>
<serialNumber>FSM1-126</serialNumber><UDN>`+uuid+`</UDN>
<pnpx:X_deviceCategory>Other</pnpx:X_deviceCategory>
<presentationURL>`+urlBase+`</presentationURL></device></root>`)
}
func ssdp(target string, alive bool) []string {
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
		msgs = append(msgs, head+"\r\nUSN: "+usn+"\r\nLOCATION: "+urlBase+"device.xml\r\nCACHE-CONTROL: max-age=1800\r\nSERVER: Linux/5.10 UPnP/1.0 LibreFMscope/0.9.0-beta.9\r\n\r\n")
	}
	return msgs
}
func discover() {
	group := &net.UDPAddr{IP: net.IPv4(239, 255, 255, 250), Port: 1900}
	for {
		nic, e := net.InterfaceByName("eth0")
		if e != nil {
			time.Sleep(5 * time.Second)
			continue
		}
		c, e := net.ListenMulticastUDP("udp4", nic, group)
		if e != nil {
			log.Print(e)
			time.Sleep(5 * time.Second)
			continue
		}
		var buf [2048]byte
		for tries := 0; ; tries++ {
			for _, pkt := range ssdp("", true) {
				_, _ = c.WriteToUDP([]byte(pkt), group)
			}
			gap := 300 * time.Second
			if tries < 3 {
				gap = 5 * time.Second
			}
			_ = c.SetReadDeadline(time.Now().Add(gap))
			for {
				n, addr, e := c.ReadFromUDP(buf[:])
				if e != nil {
					break
				}
				msg := string(buf[:n])
				if !strings.HasPrefix(msg, "M-SEARCH * HTTP/1.1") || !strings.Contains(strings.ToLower(msg), "ssdp:discover") || !strings.HasPrefix(addr.IP.String(), "10.0.9.") {
					continue
				}
				for _, line := range strings.Split(msg, "\r\n") {
					name, val, ok := strings.Cut(line, ":")
					if !ok || !strings.EqualFold(name, "ST") {
						continue
					}
					for _, pkt := range ssdp(strings.TrimSpace(val), false) {
						_, _ = c.WriteToUDP([]byte(pkt), addr)
					}
					break
				}
			}
		}
	}
}
