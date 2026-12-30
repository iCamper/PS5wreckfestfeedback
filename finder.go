package main

import "sort"

// The game keeps each car's live transform just before a text label such as
// "carRootNode00". SpaceMonkey found the matrix 136 bytes before the label.
// That is tried first; nearby spots are kept as spares in case a patch moved it.
const knownOffset = -136

type memReader func(addr uint64, buf []byte) bool

type candidate struct {
	label  uint64
	offset int
	first  Pose
	moved  bool
}

func (c candidate) addr() uint64 { return uint64(int64(c.label) + int64(c.offset)) }

func findCandidates(read memReader, labels []uint64) []candidate {
	var out []candidate
	const span = 512
	buf := make([]byte, 2*span)
	for _, l := range labels {
		if l < span {
			continue
		}
		if read(l-span, buf) {
			for off := -span; off+matrixSize <= span; off += 4 {
				if p, ok := parsePose(buf[off+span:]); ok {
					out = append(out, candidate{label: l, offset: off, first: p})
				}
			}
			continue
		}
		one := make([]byte, matrixSize)
		if read(l-136, one) {
			if p, ok := parsePose(one); ok {
				out = append(out, candidate{label: l, offset: knownOffset, first: p})
			}
		}
	}
	rank := func(o int) int {
		d := o - knownOffset
		if d < 0 {
			d = -d
		}
		return d
	}
	sort.SliceStable(out, func(i, j int) bool { return rank(out[i].offset) < rank(out[j].offset) })
	if len(out) > 400 {
		out = out[:400]
	}
	return out
}

// pickMoving returns the best candidate that has actually moved like a car.
func pickMoving(read memReader, cs []candidate) (candidate, bool) {
	buf := make([]byte, matrixSize)
	for i := range cs {
		if !read(cs[i].addr(), buf) {
			continue
		}
		p, ok := parsePose(buf)
		if ok && p.Pos.sub(cs[i].first.Pos).length() > 0.5 {
			return cs[i], true
		}
	}
	return candidate{}, false
}
