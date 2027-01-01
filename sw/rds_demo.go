package main

// A real RDS-encoded synthetic signal is used in -demo mode. The following
// identity is deliberately test data, and must never be mistaken for an
// off-air station report.
func demoRDSLevels() []float64 {
	bits := make([]bool, 0, 8*104)
	ps := "EUROPA+ "
	rt := "LIBREFM RDS TEST - DEMO SIGNAL ONLY  "
	for n := 0; n < 8; n++ {
		seg := n % 4
		b := uint16(1<<10 | 10<<5 | uint16(seg))
		psWord := uint16(ps[2*seg])<<8 | uint16(ps[2*seg+1])
		// 0A PS with two AF codes.
		demoAppendGroup(&bits, [4]uint16{0xE123, b, 0x0102, psWord})
		rtSeg := n % 8
		i := rtSeg * 4
		chars := [4]byte{' ', ' ', ' ', ' '}
		for k := 0; k < 4 && i+k < len(rt); k++ {
			chars[k] = rt[i+k]
		}
		demoAppendGroup(&bits, [4]uint16{0xE123, uint16(2<<12) | uint16(rtSeg), uint16(chars[0])<<8 | uint16(chars[1]), uint16(chars[2])<<8 | uint16(chars[3])})
	}
	state := false
	result := make([]float64, len(bits))
	for i, b := range bits {
		if b {
			state = !state
		}
		if state {
			result[i] = 1
		} else {
			result[i] = -1
		}
	}
	// Repeating a stream with an odd count of 1 bits may invert polarity
	// between repetitions; differential decoding is insensitive to this.
	return result
}
func demoAppendGroup(dst *[]bool, g [4]uint16) {
	offsets := [4]uint32{rdsOffsetA, rdsOffsetB, rdsOffsetC, rdsOffsetD}
	if (g[1]>>11)&1 != 0 {
		offsets[2] = rdsOffsetCP
	}
	for k, word := range g {
		data := uint32(word) << 10
		code := data | (rdsRemainder(data) ^ offsets[k])
		for j := 25; j >= 0; j-- {
			*dst = append(*dst, code&(uint32(1)<<uint(j)) != 0)
		}
	}
}
