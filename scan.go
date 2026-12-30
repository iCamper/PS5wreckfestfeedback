package main

import "bytes"

const chunk = 4 << 20

// scanLabels finds every copy of label in the given memory regions.
func scanLabels(regions [][2]uint64, read func(uint64, []byte) int, label []byte, stop func() bool) []uint64 {
	var hits []uint64
	buf := make([]byte, chunk+len(label))
	for _, r := range regions {
		for at := uint64(0); at < r[1]; at += chunk {
			if stop() || len(hits) >= 256 {
				return hits
			}
			// Overlap chunks slightly so a label across the join is not missed.
			n := uint64(len(buf))
			if left := r[1] - at; left < n {
				n = left
			}
			got := read(r[0]+at, buf[:n])
			for i := 0; i < got; {
				j := bytes.Index(buf[i:got], label)
				if j < 0 {
					break
				}
				if i+j < chunk {
					hits = append(hits, r[0]+at+uint64(i+j))
				}
				i += j + 1
			}
		}
	}
	return hits
}
