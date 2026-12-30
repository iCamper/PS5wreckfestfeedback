package main

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/rand"
	"os"
	"testing"
)

func mat(yaw float64, pos Vec) []byte {
	s, c := math.Sin(yaw), math.Cos(yaw)
	f := []float64{c, 0, -s, 0, 0, 1, 0, 0, s, 0, c, 0, pos[0], pos[1], pos[2], 1}
	b := make([]byte, 64)
	for i, v := range f {
		binary.LittleEndian.PutUint32(b[i*4:], math.Float32bits(float32(v)))
	}
	return b
}

var (
	fps, wobble = 60.0, 0.0
	fixed       = false // physics locked to 60 steps whatever the frame rate
)

// drive runs a game at fps, with uneven frames, sampled with jittery polling.
func drive(secs float64, st func(t float64) (yaw float64, p Vec), each func(t float64, m Motion)) {
	var k Tracker
	rng := rand.New(rand.NewSource(1))
	shown, next := 1.0, 1.0
	for i := 0; i < int(secs*600); i++ {
		t := 1 + float64(i)/600 + 0.001*rng.Float64()
		for next <= t {
			shown = next
			next += (1 + wobble*(rng.Float64()*2-1)) / fps
		}
		gt := shown
		if fixed {
			gt = math.Floor(gt*60) / 60
		}
		y, p := st(gt)
		pose, ok := parsePose(mat(y, p))
		if !ok {
			panic("pose")
		}
		k.Add(t, pose)
		each(t, k.Motion(t))
	}
}

func TestMain(m *testing.M) {
	code := 0
	// Known limit: physics locked to 60 steps shown at an uneven 75 fps can still
	// give a short false crash kick when braking hard or above 200 km/h.
	for _, c := range [][3]float64{{60, 0}, {60, .15}, {144, 0}, {144, .3}, {100, .2}, {40, .1}, {144, .1, 1}} {
		fps, wobble, fixed = c[0], c[1], c[2] == 1
		fmt.Println("--- fps", fps, "wobble", wobble, "fixed", fixed)
		code |= m.Run()
	}
	os.Exit(code)
}

func labels(secs, brake, gas float64, st func(float64) (float64, Vec)) map[string]int {
	var f Feel
	out := map[string]int{}
	drive(secs, st, func(t float64, m Motion) {
		_, _, l := f.Update(t, m, brake, gas, defaultConfig())
		out[l]++
	})
	return out
}

func TestEncoding(t *testing.T) {
	if e := resist(flat(5, 8)); e != (Effect{0x21, 0xE0, 0x03, 0, 0x80, 0xFF, 0x3F}) {
		t.Fatalf("% x", e)
	}
	if e := buzz(flat(0, 1), 30); e != (Effect{0x26, 0xFF, 0x03, 0, 0, 0, 0, 0, 0, 30}) {
		t.Fatalf("% x", e)
	}
	if resist(Zones{}) != effectOff() {
		t.Fatal("empty")
	}
}

func TestCruise(t *testing.T) {
	st := func(t float64) (float64, Vec) { return 0.5, Vec{30 * t * math.Sin(.5), 0, 30 * t * math.Cos(.5)} }
	drive(3, st, func(tt float64, m Motion) {
		if tt > 1.3 && (math.Abs(m.Speed-30) > 7 || m.Slip > 2) {
			t.Fatalf("%v %+v", tt, m)
		}
	})
	l := labels(5, 0, 1, st)
	t.Log(l)
	if l["HIT"]+l["sliding"]+l["landing"]+l["airborne"]+l["launch"] > 0 {
		t.Fatal("false effects while cruising")
	}
}

func TestFastCruiseNoFalseHit(t *testing.T) {
	l := labels(10, 0, 1, func(t float64) (float64, Vec) { return 0, Vec{0, 0, 60 * t} })
	t.Log(l)
	if l["HIT"] > 0 {
		t.Fatal("false hit")
	}
}

func TestSlide(t *testing.T) {
	l := labels(3, 0, .8, func(t float64) (float64, Vec) { return 0.6, Vec{0, 0, 20 * t} })
	t.Log(l)
	if l["sliding"] < 400 {
		t.Fatal("no slide")
	}
}

func TestCrash(t *testing.T) {
	l := labels(3, 0, .5, func(t float64) (float64, Vec) {
		if t < 2.5 {
			return 0, Vec{0, 0, 25 * t}
		}
		return 0, Vec{0, 0, 62.5 + 8*(t-2.5)}
	})
	t.Log(l)
	if l["HIT"] < 60 || l["HIT"] > 390 {
		t.Fatal("hit")
	}
}

func TestJumpAndHardBrake(t *testing.T) {
	l := labels(4, 0, .5, func(t float64) (float64, Vec) {
		y := 0.0
		if d := t - 2; d > 0 && d < 1 {
			y = 4.9*d - 4.9*d*d
		}
		return 0, Vec{0, y, 25 * t}
	})
	t.Log(l)
	if l["airborne"] < 80 || l["landing"] == 0 {
		t.Fatal("jump")
	}
	b := labels(2, 1, 0, func(t float64) (float64, Vec) { return 0, Vec{0, 0, 30*(t-1) - 4.5*(t-1)*(t-1)} })
	t.Log(b)
	if b["hard braking"] < 300 || b["HIT"] > 0 {
		t.Fatal("brake")
	}
}

func TestRespawnAndFreeze(t *testing.T) {
	l := labels(3, 0, .5, func(t float64) (float64, Vec) {
		if t < 2 {
			return 0, Vec{0, 0, 20 * t}
		}
		return 1, Vec{500, 3, 100}
	})
	t.Log(l)
	if l["HIT"] > 0 || l["basic"] < 100 {
		t.Fatal("respawn")
	}
}

func TestFinder(t *testing.T) {
	for _, off := range []int{-136, -72, 200} {
		mem := make([]byte, 8192)
		read := func(a uint64, b []byte) bool {
			if a < 0x10000 || a+uint64(len(b)) > 0x10000+8192 {
				return false
			}
			copy(b, mem[a-0x10000:])
			return true
		}
		copy(mem[4096-400:], mat(0, Vec{}))
		copy(mem[4096+off:], mat(0.3, Vec{10, 1, 10}))
		cs := findCandidates(read, []uint64{0x11000})
		if _, ok := pickMoving(read, cs); ok {
			t.Fatal("nothing moved yet")
		}
		copy(mem[4096+off:], mat(0.3, Vec{10, 1, 12}))
		c, ok := pickMoving(read, cs)
		if !ok || c.offset != off {
			t.Fatal(off, c, ok)
		}
	}
}

func TestConfig(t *testing.T) {
	if parseConfig(defaultConfig().render()) != defaultConfig() {
		t.Fatal("settings do not survive a save")
	}
	c := parseConfig("\ufeffbrake_resistance=99\r\nslide_buzz = junk\r\nplayer_slot = 7 ; me\r\n")
	if c.Brake != 2 || c.Slide != 1 || c.Slot != 7 || c.Intensity != 1 {
		t.Fatal(c)
	}
	if parseConfig(c.render()) != c {
		t.Fatal("changed settings do not survive a save")
	}
}

func TestIntensityAndPreview(t *testing.T) {
	for _, s := range settings[:7] {
		f, some := Feel{}, false
		for i := 0; i < 1000; i++ {
			l, r, ok := preview(s.key, &f, float64(i)/100, 0, 0, defaultConfig())
			if !ok {
				break
			}
			some = some || l != effectOff() || r != effectOff()
		}
		if !some {
			t.Fatal("silent preview", s.key)
		}
		c := defaultConfig()
		c.Intensity = 0
		f = Feel{}
		for i := 0; i < 600; i++ {
			if l, r, _ := preview(s.key, &f, float64(i)/100, 0, 0, c); l != effectOff() || r != effectOff() {
				t.Fatal("not silent at zero", s.key)
			}
		}
	}
	z := Zones{0, 1, 2, 3, 4, 5, 6, 7, 8, 8}
	if v := buzz(z, 40).view(); v.Zones != z || v.Hz != 40 || v.Kind != "buzz" {
		t.Fatal(v)
	}
}

func TestBluetoothCRC(t *testing.T) {
	r := buildReport(true, effectOff(), effectOff())
	if len(r) != 78 || r[0] != 0x31 || r[2] != 0x0C || r[12] != 5 || r[23] != 5 {
		t.Fatalf("% x", r)
	}
	u := buildReport(false, effectOff(), effectOff())
	if u[0] != 2 || u[1] != 0x0C || u[2] != 0 || u[11] != 5 || u[22] != 5 {
		t.Fatalf("% x", u)
	}
}

func TestScan(t *testing.T) {
	mem := make([]byte, 2*chunk+100)
	want := []uint64{5, chunk - 6, 2 * chunk}
	for _, w := range want {
		copy(mem[w:], "carRootNode00")
	}
	got := scanLabels([][2]uint64{{1000, uint64(len(mem))}}, func(a uint64, b []byte) int { return copy(b, mem[a-1000:]) }, []byte("carRootNode00"), func() bool { return false })
	if len(got) != 3 || got[0] != 1005 || got[1] != 1000+chunk-6 || got[2] != 1000+2*chunk {
		t.Fatal(got)
	}
}
