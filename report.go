package main

import (
	"encoding/binary"
	"hash/crc32"
)

// buildReport makes a controller message that changes only the two triggers.
// Rumble and lights are not flagged, so the game stays in charge of them.
func buildReport(bluetooth bool, left, right Effect) []byte {
	const flagTriggers = 0x04 | 0x08
	size, base := 48, 1
	if bluetooth {
		size, base = 78, 2
	}
	r := make([]byte, size)
	r[0] = 0x02
	if bluetooth {
		r[0], r[1] = 0x31, 0x02
	}
	r[base] = flagTriggers
	copy(r[base+10:], right[:])
	copy(r[base+21:], left[:])
	if bluetooth {
		sum := crc32.ChecksumIEEE(append([]byte{0xA2}, r[:74]...))
		binary.LittleEndian.PutUint32(r[74:], sum)
	}
	return r
}

// pedals pulls L2 and R2 travel (0..1) out of an input message.
func pedals(b []byte) (l, r float64, ok bool) {
	i := 0
	switch {
	case len(b) >= 64 && b[0] == 0x31:
		i = 6
	case len(b) == 64 && b[0] == 0x01:
		i = 5
	case len(b) >= 10 && b[0] == 0x01:
		i = 8
	default:
		return 0, 0, false
	}
	return float64(b[i]) / 255, float64(b[i+1]) / 255, true
}
