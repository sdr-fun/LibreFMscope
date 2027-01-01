package main

import (
	"encoding/binary"
	"math"
)

// The stereo tap is 64 kHz after 50 us de-emphasis. Three interpolating
// FIR phases turn every four inputs into three outputs, independent of
// capture block boundaries. Leave the 0..15 kHz programme band untouched.
const srcTaps = 32

var srcPhases = func() (bank [3][srcTaps]float32) {
	for phase := range bank {
		var sum float64
		for i := range bank[phase] {
			t := float64(i) - (srcTaps-1)/2.0 + float64(phase)/3
			a := 2 * math.Pi * t / srcTaps
			w := 0.42 + 0.5*math.Cos(a) + 0.08*math.Cos(2*a)
			x := w * math.Sin(2*math.Pi*19500*t/64000) / (math.Pi * t)
			bank[phase][i] = float32(x)
			sum += x
		}
		for i := range bank[phase] {
			bank[phase][i] /= float32(sum)
		}
	}
	return
}()

// The ARM process drains the FPGA every 4 ms, but spectrum calculation or
// a Linux scheduling pause can delay a whole group of capture blocks.
// Fill 96 ms before unmuting. Target 92 ms after a packet, leaving room
// for delayed input in the 256 ms ring and for the interpolation history.
const pcmPrefill = 96 * 64
const pcmTarget = pcmPrefill - 4*64
const pcmMask = 16383

type pcmRing struct {
	data       [pcmMask + 1][2]float32
	head, tail int
	ready      bool
}

func (q *pcmRing) available() int { return q.head - q.tail }
func (q *pcmRing) add(b []byte) bool {
	overflow := q.available()+len(b)/4 > len(q.data)-srcTaps
	if overflow {
		*q = pcmRing{}
	}
	for len(b) >= 4 {
		q.data[q.head&pcmMask] = [2]float32{float32(int16(binary.LittleEndian.Uint16(b))), float32(int16(binary.LittleEndian.Uint16(b[2:])))}
		q.head++
		b = b[4:]
	}
	return overflow
}
func putSample(b []byte, value float32) {
	// The source is S16. Preserve the fractional bits from interpolation
	// when packing signed, interleaved big-endian L24 for network transport.
	x := int32(max(-8388608, min(8388607, value*256)))
	b[0], b[1], b[2] = byte(x>>16), byte(x>>8), byte(x)
}
func (q *pcmRing) fill(dst []byte) {
	for len(dst) >= 18 {
		for phase := 0; phase < 3; phase++ {
			var l, r float32
			for i, w := range srcPhases[phase] {
				v := q.data[(q.tail+phase-i)&pcmMask]
				l += v[0] * w
				r += v[1] * w
			}
			putSample(dst, l)
			putSample(dst[3:], r)
			dst = dst[6:]
		}
		q.tail += 4
	}
}
