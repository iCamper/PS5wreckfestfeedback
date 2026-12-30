package main

import (
	"encoding/binary"
	"math"
)

type Vec [3]float64

func (a Vec) sub(b Vec) Vec     { return Vec{a[0] - b[0], a[1] - b[1], a[2] - b[2]} }
func (a Vec) mul(k float64) Vec { return Vec{a[0] * k, a[1] * k, a[2] * k} }
func (a Vec) dot(b Vec) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }
func (a Vec) length() float64   { return math.Sqrt(a.dot(a)) }

// Pose is the car's position and which way it faces.
type Pose struct{ Right, Up, Fwd, Pos Vec }

const matrixSize = 64

// parsePose reads a 4x4 float matrix and rejects anything that is not a
// proper rotation plus a sensible position.
func parsePose(b []byte) (Pose, bool) {
	var p Pose
	if len(b) < matrixSize {
		return p, false
	}
	rows := [4]*Vec{&p.Right, &p.Up, &p.Fwd, &p.Pos}
	for r := 0; r < 4; r++ {
		for c := 0; c < 3; c++ {
			f := float64(math.Float32frombits(binary.LittleEndian.Uint32(b[(r*4+c)*4:])))
			if math.IsNaN(f) || math.IsInf(f, 0) || math.Abs(f) > 50000 {
				return p, false
			}
			rows[r][c] = f
		}
	}
	const tol = 0.03
	for _, v := range []Vec{p.Right, p.Up, p.Fwd} {
		if math.Abs(v.length()-1) > tol {
			return p, false
		}
	}
	if math.Abs(p.Right.dot(p.Up)) > tol || math.Abs(p.Right.dot(p.Fwd)) > tol || math.Abs(p.Up.dot(p.Fwd)) > tol {
		return p, false
	}
	return p, true
}

type sample struct {
	t float64
	p Pose
}

// Tracker works out speed, slide and jolts from successive poses.
//
// We only see a pose a moment after the game wrote it, so arrival times wobble.
// At 60 m/s a few milliseconds of wobble looks like a crash. Speeds are
// therefore fitted over several poses, and the tracker learns how noisy the
// forward direction is and ignores jolts that are no bigger than that noise.
type Tracker struct {
	s          []sample
	lastChange float64
	fresh      bool
	noise      float64 // typical false forward jolt, m/s^2
}

const (
	window    = 0.07 // seconds used for each velocity estimate
	maxSpeed  = 130  // m/s; anything faster is a respawn, not driving
	frozenFor = 0.35
)

func (k *Tracker) Reset() { k.s = k.s[:0] }

// Frozen is how long since the car last changed position.
func (k *Tracker) Frozen(now float64) float64 { return now - k.lastChange }

func (k *Tracker) Add(now float64, p Pose) {
	if n := len(k.s); n > 0 {
		last := k.s[n-1]
		if last.p == p {
			return
		}
		dt := now - last.t
		if dt > 0.25 || p.Pos.sub(last.p.Pos).length() > maxSpeed*math.Max(dt, 0.02)+0.5 {
			k.Reset()
		}
	}
	k.lastChange = now
	k.fresh = true
	k.s = append(k.s, sample{now, p})
	for len(k.s) > 2 && now-k.s[1].t > 3*window {
		k.s = k.s[1:]
	}
}

// fit returns the best straight-line velocity through a run of samples.
func fit(s []sample) (v Vec, mid float64) {
	n := float64(len(s))
	var mp Vec
	for _, x := range s {
		mid += x.t / n
		mp = mp.sub(x.p.Pos.mul(-1 / n))
	}
	var tt float64
	for _, x := range s {
		d := x.t - mid
		tt += d * d
		v = v.sub(x.p.Pos.sub(mp).mul(-d))
	}
	return v.mul(1 / tt), mid
}

func (k *Tracker) Motion(now float64) Motion {
	var m Motion
	n := len(k.s)
	if n < 5 || k.Frozen(now) > frozenFor {
		return m
	}
	c := k.s[n-1]
	// Split the recent samples into an older and a newer half.
	split, start := -1, -1
	for i := n - 1; i >= 0; i-- {
		if split < 0 && c.t-k.s[i].t >= window*0.95 && n-1-i >= 2 {
			split = i
		}
		if split >= 0 && k.s[split].t-k.s[i].t >= window*0.95 && split-i >= 2 {
			start = i
			break
		}
	}
	if start < 0 {
		return m
	}
	v2, t2 := fit(k.s[split:])
	v1, t1 := fit(k.s[start : split+1])
	acc := v2.sub(v1).mul(1 / (t2 - t1))

	m.Speed = v2.length()
	m.Live = m.Speed > 0.3
	if m.Speed > 2 {
		m.Slip = math.Atan2(math.Abs(v2.dot(c.p.Right)), math.Abs(v2.dot(c.p.Fwd))) * 180 / math.Pi
	}
	m.Vertical = acc[1]

	// Timing error only shows up along the direction of travel and grows with
	// speed, so that part of a jolt has to clear a speed-based margin.
	flat := Vec{acc[0], 0, acc[2]}
	ref := v1
	if v2.length() > v1.length() {
		ref = v2
	}
	ref[1] = 0
	along := 0.0
	if l := ref.length(); l > 0.5 {
		along = flat.dot(ref.mul(1 / l))
	}
	side := math.Sqrt(math.Max(0, flat.dot(flat)-along*along))
	margin := 0.5*ref.length() + 3*k.noise
	m.Hit = math.Hypot(side, math.Max(0, math.Abs(along)-margin))
	if k.fresh {
		k.fresh = false
		// Learn quickly when it is noisy, forget slowly, and never let one
		// real crash teach us much.
		x := math.Min(math.Abs(along), 2*k.noise+12)
		rate := 0.01
		if x > k.noise {
			rate = 0.08
		}
		k.noise += (x - k.noise) * rate
	}
	return m
}
