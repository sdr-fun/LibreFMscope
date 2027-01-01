package main

import (
	"net"
	"os"
	"strings"
	"testing"
	"time"
)

// Only the isolated QEMU guest runs this check on its own virtual interface.
func TestGuestDiscovery(t *testing.T) {
	if os.Getenv("ISOLATED_GUEST") != "1" {
		t.Skip("isolated QEMU integration only")
	}
	nic, e := net.InterfaceByName("eth0")
	if e != nil {
		t.Fatal(e)
	}
	ips, _ := nic.Addrs()
	t.Log(ips)
	go watchEthernet("fmscope", nil)
	time.Sleep(time.Second)
	c, e := net.DialUDP("udp4", &net.UDPAddr{IP: net.ParseIP(directIP)}, &net.UDPAddr{IP: net.ParseIP(directIP), Port: 1900})
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(4 * time.Second))
	if _, e = c.Write([]byte("M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: upnp:rootdevice\r\n\r\n")); e != nil {
		t.Fatal(e)
	}
	var buf [2048]byte
	n, e := c.Read(buf[:])
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(string(buf[:n]), "LOCATION: http://10.0.9.126/device.xml") {
		t.Fatal(string(buf[:n]))
	}
	t.Log(string(buf[:n]))
	checkGuestName(t, net.ParseIP(directIP))
}
