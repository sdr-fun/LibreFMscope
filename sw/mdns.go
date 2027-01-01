package main

import (
	dns "golang.org/x/net/dns/dnsmessage"
	"net"
	"strings"
)

// Only answer IPv4 lookups for the configured single-label hostname on
// this link. The router owns unqualified DNS. We own the .local name.
func (id identity) mdnsReply(packet []byte, legacy bool) ([]byte, bool) {
	var parser dns.Parser
	h, err := parser.Start(packet)
	if err != nil || h.Response || h.OpCode != 0 {
		return nil, false
	}
	name := id.host + ".local."
	for {
		q, e := parser.Question()
		if e != nil {
			return nil, false
		}
		if q.Class&0x7fff != dns.ClassINET || (q.Type != dns.TypeA && q.Type != dns.TypeALL) || !strings.EqualFold(q.Name.String(), name) {
			continue
		}
		ip := net.ParseIP(id.ip).To4()
		if ip == nil {
			return nil, false
		}
		a := dns.ResourceHeader{Name: q.Name, Type: dns.TypeA, Class: dns.ClassINET | 0x8000, TTL: 120}
		reply := dns.Message{Header: dns.Header{Response: true, Authoritative: true}}
		if legacy {
			reply.ID = h.ID
			reply.Questions = []dns.Question{q}
			a.Class, a.TTL = dns.ClassINET, 10
		}
		reply.Answers = []dns.Resource{{Header: a, Body: &dns.AResource{A: [4]byte(ip)}}}
		data, e := reply.Pack()
		if e != nil {
			return nil, false
		}
		return data, legacy || q.Class&0x8000 != 0
	}
}
func (id identity) serveMDNS(c *net.UDPConn, n *net.IPNet) {
	setMDNSTTL(c)
	var buf [9000]byte
	for {
		size, addr, e := c.ReadFromUDP(buf[:])
		if e != nil {
			return
		}
		if !n.Contains(addr.IP) {
			continue
		}
		data, unicast := id.mdnsReply(buf[:size], addr.Port != 5353)
		if len(data) == 0 {
			continue
		}
		dst := mdnsGroup
		if unicast {
			dst = addr
		}
		_, _ = c.WriteToUDP(data, dst)
	}
}
