package main

import "math"

// ---------- DualSense trigger effect encoding ----------
// Each trigger takes 11 bytes: a mode, then parameters. The travel is split
// into 10 zones, each with a strength of 0 (nothing) to 8 (strongest).

type Effect [11]byte
type Zones [10]int

func effectOff() Effect { return Effect{0x05} }

func packZones(e *Effect, z Zones) bool {
	var active uint16
	var force uint32
	for i, s := range z {
		if s <= 0 {
			continue
		}
		if s > 8 {
			s = 8
		}
		active |= 1 << i
		force |= uint32(s-1) << (3 * i)
	}
	e[1], e[2] = byte(active), byte(active>>8)
	e[3], e[4], e[5], e[6] = byte(force), byte(force>>8), byte(force>>16), byte(force>>24)
	return active != 0
}

// resist pushes back against the finger.
func resist(z Zones) Effect {
	e := Effect{0x21}
	if !packZones(&e, z) {
		return effectOff()
	}
	return e
}

// buzz shakes the trigger at hz.
func buzz(z Zones, hz int) Effect {
	e := Effect{0x26}
	if hz <= 0 || !packZones(&e, z) {
		return effectOff()
	}
	if hz > 120 {
		hz = 120
	}
	e[9] = byte(hz)
	return e
}

func flat(from, strength int) Zones {
	var z Zones
	for i := range z {
		if i >= from {
			z[i] = strength
		}
	}
	return z
}

// ramp goes from lo at the top of the travel to hi at the bottom.
func ramp(from int, lo, hi float64) Zones {
	var z Zones
	for i := from; i < 10; i++ {
		t := float64(i-from) / float64(9-from)
		z[i] = int(math.Round(lo + (hi-lo)*t))
	}
	return z
}

func (z Zones) scale(k float64) Zones {
	for i := range z {
		if z[i] > 0 {
			z[i] = int(math.Round(math.Min(8, float64(z[i])*k)))
		}
	}
	return z
}

// ---------- What the car is doing ----------

type Motion struct {
	Live     bool    // the car is moving in a running race
	Speed    float64 // m/s
	Slip     float64 // degrees between where the car points and where it goes
	Hit      float64 // m/s^2, sideways or front/back jolt
	Vertical float64 // m/s^2, up is positive
}

// ---------- Turning that into trigger feel ----------

type Feel struct {
	hitUntil, landUntil float64
	hitPower            int
	airSince, lastFall  float64
	inAir               bool
	launch, slide, lock bool
}

func quant(v, step float64) int { return int(math.Round(v/step) * step) }

func clamp(v, a, b float64) float64 { return math.Max(a, math.Min(b, v)) }

// Update takes time in seconds and pedal travel 0..1, and returns left (brake)
// and right (throttle) effects.
func (f *Feel) Update(now float64, m Motion, brake, gas float64, c Config) (l, r Effect, label string) {
	c = c.strength()
	baseL := ramp(1, 1, 5).scale(c.Brake)
	baseR := ramp(1, 1, 2).scale(c.Throttle)
	if !m.Live {
		*f = Feel{}
		return resist(baseL), resist(baseR), "basic"
	}

	// Airborne: free fall means roughly -9.8 vertical acceleration.
	if m.Speed > 5 && m.Vertical < -7 && m.Vertical > -13 {
		if f.airSince == 0 {
			f.airSince = now
		}
		f.lastFall = now
		if now-f.airSince > 0.15 {
			f.inAir = true
		}
	} else if f.inAir && m.Vertical > 4 {
		f.landUntil = now + 0.16
		f.inAir, f.airSince = false, 0
	} else if now-f.lastFall > 0.12 {
		f.inAir, f.airSince = false, 0
	}

	if c.Hits > 0 && m.Hit > c.HitThreshold {
		p := int(math.Round(clamp(3+(m.Hit-c.HitThreshold)/12, 3, 8)))
		if now > f.hitUntil || p > f.hitPower {
			f.hitPower = p
		}
		f.hitUntil = now + 0.12 + 0.025*float64(f.hitPower)
	}
	if now < f.hitUntil {
		e := buzz(flat(0, f.hitPower).scale(c.Hits), 28)
		return e, e, "HIT"
	}
	if c.Hits > 0 && now < f.landUntil {
		e := buzz(flat(0, 5).scale(c.Hits), 38)
		return e, e, "landing"
	}
	if f.inAir && c.Air {
		return resist(baseL), effectOff(), "airborne"
	}

	label = "driving"

	// Brake: stiffer the faster you go.
	top := 4 + float64(quant(clamp(m.Speed/40, 0, 1)*4, 1))
	l = resist(ramp(1, 1, top).scale(c.Brake))
	// Heavy braking judder. Start and stop points differ so it does not flicker.
	if f.lock {
		f.lock = brake > 0.65 && m.Speed > 2.5
	} else {
		f.lock = brake > 0.80 && m.Speed > 5
	}
	if f.lock && c.Judder > 0 {
		hz := quant(clamp(10+m.Speed*0.5, 10, 30), 4)
		s := 3
		if m.Slip > c.SlideStart {
			s = 5
		}
		l = buzz(flat(2, s).scale(c.Judder), hz)
		label = "hard braking"
	}

	// Throttle: light spring, plus a buzz when sliding or launching.
	r = resist(ramp(1, 1, 2).scale(c.Throttle))
	if f.slide {
		f.slide = m.Slip > c.SlideStart*0.65 && m.Speed > 4 && gas > 0.10
	} else {
		f.slide = m.Slip > c.SlideStart && m.Speed > 6 && gas > 0.20
	}
	if f.launch {
		f.launch = gas > 0.6 && m.Speed < 11
	} else {
		f.launch = gas > 0.8 && m.Speed < 7
	}
	switch {
	case f.slide && c.Slide > 0:
		k := clamp((m.Slip-c.SlideStart)/35, 0, 1)
		r = buzz(flat(1, 2+int(math.Round(k*4))).scale(c.Slide), quant(25+k*30, 5))
		label = "sliding"
	case f.launch && c.Launch > 0:
		r = buzz(flat(2, 3).scale(c.Launch), quant(22+m.Speed*2.5, 5))
		label = "launch"
	}
	return
}

// preview plays one effect using the same rules as real driving, so what you
// feel in the settings window is what you get in the game.
func preview(name string, f *Feel, t, brake, gas float64, c Config) (l, r Effect, ok bool) {
	m := Motion{Live: true, Speed: 28}
	off := effectOff()
	switch name {
	case "brake_resistance":
		l, _, _ = f.Update(t, m, 0, 0, c)
		return l, off, t < 4
	case "throttle_resistance":
		_, r, _ = f.Update(t, m, 0, 0, c)
		return off, r, t < 4
	case "hard_brake_judder":
		l, _, _ = f.Update(t, m, 1, 0, c)
		return l, off, t < 3
	case "slide_buzz":
		m.Speed, m.Slip = 20, c.SlideStart+18
		_, r, _ = f.Update(t, m, 0, 1, c)
		return off, r, t < 3
	case "launch_buzz":
		m.Speed = 1 + t*3
		_, r, _ = f.Update(t, m, 0, 1, c)
		return off, r, t < 3
	case "crash_kick":
		if t < 0.1 {
			m.Hit = c.HitThreshold + 45
		}
		l, r, _ = f.Update(t, m, 0, 0, c)
		if t > 0.1 && t >= f.hitUntil {
			l, r = off, off
		}
		return l, r, t < 0.8
	case "intensity":
		// A quick tour: stiff brake, slide buzz, then a crash.
		switch {
		case t < 2.5:
			l, _, _ = f.Update(t, m, 0, 0, c)
			return l, off, true
		case t < 5:
			m.Speed, m.Slip = 20, c.SlideStart+18
			_, r, _ = f.Update(t, m, 0, 1, c)
			return off, r, true
		}
		if t < 5.1 {
			m.Hit = c.HitThreshold + 45
		}
		l, r, _ = f.Update(t, m, 0, 0, c)
		if t > 5.1 && t >= f.hitUntil {
			l, r = off, off
		}
		return l, r, t < 5.8
	}
	return off, off, false
}

// EffectView is an effect unpacked for drawing.
type EffectView struct {
	Kind  string `json:"kind"` // off, push or buzz
	Zones Zones  `json:"zones"`
	Hz    int    `json:"hz"`
}

func (e Effect) view() EffectView {
	v := EffectView{Kind: "off"}
	switch e[0] {
	case 0x21:
		v.Kind = "push"
	case 0x26:
		v.Kind, v.Hz = "buzz", int(e[9])
	default:
		return v
	}
	active := uint16(e[1]) | uint16(e[2])<<8
	force := uint32(e[3]) | uint32(e[4])<<8 | uint32(e[5])<<16 | uint32(e[6])<<24
	for i := range v.Zones {
		if active>>i&1 == 1 {
			v.Zones[i] = int(force>>(3*i)&7) + 1
		}
	}
	return v
}
