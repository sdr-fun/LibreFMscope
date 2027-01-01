package main

// Go port of the transmit side of AntminerS9_Digiton_E1/AES67:
// aes67_gateway.c (RTP/RTCP), sap_session.py and livewire_discovery.py.
// No E1 timeslots, clock election, GPIO, or remote routing on LibreSDR.
import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"net"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type outputConfig struct {
	Enabled bool   `json:"enabled"`
	Channel int    `json:"channel"`
	Name    string `json:"name"`
	Ptime   int    `json:"ptime"`
}

func (c outputConfig) valid() bool {
	maxBytes := 96
	if c.Ptime == 5 {
		maxBytes = 15
	} // PSNM is 16 bytes including the terminal NUL.
	return (c.Ptime == 1 || c.Ptime == 5) && c.Channel >= 1 && c.Channel <= 32767 &&
		len(c.Name) > 0 && len(c.Name) <= maxBytes && utf8.ValidString(c.Name) &&
		strings.TrimSpace(c.Name) == c.Name && strings.IndexFunc(c.Name, func(r rune) bool { return !unicode.IsPrint(r) }) < 0
}
func (c outputConfig) group() net.IP { return net.IPv4(239, 192, byte(c.Channel>>8), byte(c.Channel)) }
func (c outputConfig) sdp(ip net.IP, sid uint64) []byte {
	return []byte(fmt.Sprintf("v=0\r\no=- %d 1 IN IP4 %s\r\ns=%s\r\nc=IN IP4 %s/1\r\nt=0 0\r\nm=audio 5004 RTP/AVP 96\r\na=rtpmap:96 L24/48000/2\r\na=ptime:%d\r\na=sendonly\r\na=ts-refclk:local\r\na=mediaclk:sender\r\n", sid, ip, c.Name, c.group(), c.Ptime))
}
func sapMessage(ip net.IP, sdp []byte, withdraw bool) []byte {
	id := uint16(crc32.ChecksumIEEE(sdp))
	if id == 0 {
		id = 1
	}
	msg := binary.BigEndian.AppendUint16([]byte{0x20, 0}, id)
	msg = append(msg, ip.To4()...)
	msg = append(msg, "application/sdp\x00"...)
	if withdraw {
		msg[0] = 0x24
		sdp = []byte(strings.Split(string(sdp), "\r\n")[1] + "\r\n")
	}
	return append(msg, sdp...)
}

// Livewire v2 ADVT type 1, same field layout as the E1 sender. One source
// per node. The 1 ms profile is SAP-only and must not advertise Standard.
type lwFields []byte

func (b *lwFields) field(tag string, t byte, v ...byte) {
	*b = append(*b, tag...)
	*b = append(*b, t)
	if t == 3 {
		*b = binary.BigEndian.AppendUint16(*b, uint16(len(v)))
	}
	*b = append(*b, v...)
}
func (b *lwFields) u16(tag string, n uint16) { b.field(tag, 8, byte(n>>8), byte(n)) }
func (b *lwFields) u32(tag string, n uint32) {
	b.field(tag, 1, binary.BigEndian.AppendUint32(nil, n)...)
}
func (b *lwFields) label(tag, s string, width int) {
	buf := make([]byte, width)
	copy(buf, s)
	b.field(tag, 3, buf...)
}
func (b *lwFields) section(tag string, v lwFields) {
	b.field(tag, 6, binary.BigEndian.AppendUint16(nil, uint16(len(v)))...)
	*b = append(*b, v...)
}
func (c outputConfig) livewire(ip net.IP, seq, version uint32) []byte {
	if c.Ptime != 5 {
		return nil
	}
	return livewireSources([]outputConfig{c}, ip, seq, version)
}
func livewireSources(sources []outputConfig, ip net.IP, seq, version uint32) []byte {
	a := ip.To4()
	var term lwFields
	term.field("INDI", 0, 6)
	term.u32("ADVV", version)
	term.field("HWID", 8, a[2], a[3])
	term.field("INIP", 1, a...)
	term.u16("UDPC", 4000)
	term.u16("NUMS", uint16(len(sources)))
	term.label("ATRN", "LibreFMscope", 32)
	out := lwFields{3, 0, 2, 7}
	out = binary.BigEndian.AppendUint32(out, seq)
	out = append(out, make([]byte, 8)...)
	out.field("NEST", 0, byte(3+len(sources)))
	out.u16("PVER", 2)
	out.field("ADVT", 7, 1)
	out.section("TERM", term)
	for k, c := range sources {
		var source lwFields
		source.field("INDI", 0, 11)
		source.u32("PSID", uint32(c.Channel))
		source.field("SHAB", 7, 0)
		source.field("FSID", 1, c.group().To4()...)
		source.field("FAST", 7, 2)
		source.field("FASM", 7, 1)
		source.u32("BSID", 0)
		source.field("BAST", 7, 0)
		source.field("BASM", 7, 0)
		source.u32("LPID", uint32(c.Channel))
		source.field("STPL", 7, 0)
		source.label("PSNM", c.Name, 16)
		out.section(fmt.Sprintf("S%03d", k+1), source)
	}
	return out
}

type streamID struct {
	ssrc, stamp     uint32
	seq             uint16
	marker          bool
	packets, octets uint32
}

func (id *streamID) header(p []byte) {
	p[0], p[1] = 0x80, 96
	if id.marker {
		p[1] |= 128
	}
	binary.BigEndian.PutUint16(p[2:], id.seq)
	binary.BigEndian.PutUint32(p[4:], id.stamp)
	binary.BigEndian.PutUint32(p[8:], id.ssrc)
}
func (id *streamID) report(now time.Time) []byte {
	p := []byte{0x80, 200, 0, 6}
	for _, v := range []uint32{id.ssrc, uint32(now.Unix() + 2208988800),
		uint32((uint64(now.Nanosecond()) << 32) / 1e9), id.stamp, id.packets, id.octets} {
		p = binary.BigEndian.AppendUint32(p, v)
	}
	return p
}
