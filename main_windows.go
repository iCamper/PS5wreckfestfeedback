// WreckTriggers gives Wreckfest (2018, PC) adaptive triggers on a PS5 controller.
package main

import (
	"bufio"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	start   = time.Now()
	screen  = make(chan string, 64)
	logFile *os.File
)

func now() float64 { return time.Since(start).Seconds() }

// say prints without ever holding up the triggers (clicking in a console
// window pauses its output).
func say(f string, a ...any) {
	s := fmt.Sprintf(f, a...)
	if logFile != nil {
		fmt.Fprintf(logFile, "%s %s\n", time.Now().Format("15:04:05"), s)
	}
	select {
	case screen <- "\r" + fmt.Sprintf("%-78s", s) + "\n":
	default:
	}
}

func status(s string) {
	select {
	case screen <- "\r" + fmt.Sprintf("%-78.78s", s):
	default:
	}
}

type controller struct {
	pad   atomic.Pointer[Pad]
	pedal atomic.Uint32
}

// keepOpen connects to the controller, reads the pedals, and reconnects.
func (c *controller) keepOpen() {
	lastErr := ""
	for {
		p, err := openPad()
		if err != nil {
			if err.Error() != lastErr {
				lastErr = err.Error()
				say("Controller: %s. Still looking...", lastErr)
			}
			time.Sleep(time.Second)
			continue
		}
		lastErr = ""
		link := "USB"
		if p.bluetooth {
			link = "Bluetooth"
		}
		say("Controller: connected by %s.", link)
		c.pad.Store(p)
		buf := make([]byte, p.inLen)
		for {
			n, err := p.read(buf)
			if err != nil {
				break
			}
			if l, r, ok := pedals(buf[:n]); ok {
				c.pedal.Store(uint32(l*255+.5)<<8 | uint32(r*255+.5))
			}
		}
		c.pad.Store(nil)
		c.pedal.Store(0)
		time.Sleep(50 * time.Millisecond) // let any write in progress finish
		p.close()
		say("Controller: disconnected.")
	}
}

type found struct {
	game  *Game
	slot  int
	cands []candidate
	hits  int
	took  time.Duration
}

func main() {
	if alreadyRunning() {
		fmt.Println("WreckTriggers is already running in another window.")
		time.Sleep(4 * time.Second)
		return
	}
	setTitle("WreckTriggers")
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	logFile, _ = os.Create(filepath.Join(dir, "WreckTriggers.log"))
	go func() {
		for s := range screen {
			fmt.Print(s)
		}
	}()

	iniPath := filepath.Join(dir, "WreckTriggers.ini")
	if _, err := os.Stat(iniPath); os.IsNotExist(err) {
		os.WriteFile(iniPath, []byte(strings.ReplaceAll(defaultINI, "\n", "\r\n")), 0o644)
	}
	cfg := defaultConfig()
	var iniTime time.Time
	loadINI := func() {
		st, err := os.Stat(iniPath)
		if err != nil || st.ModTime().Equal(iniTime) {
			return
		}
		if b, err := os.ReadFile(iniPath); err == nil {
			first := iniTime.IsZero()
			iniTime = st.ModTime()
			cfg = parseConfig(string(b))
			if !first {
				say("Settings reloaded.")
			}
		}
	}
	loadINI()

	say("WreckTriggers - adaptive triggers for Wreckfest")
	say("Type t + Enter to test the triggers. Type a number + Enter to change car slot.")
	say("Close this window to stop. Don't run it alongside Valorant or FACEIT.")
	say("")

	ctl := &controller{}
	go ctl.keepOpen()

	typed := make(chan string)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			typed <- strings.TrimSpace(strings.ToLower(sc.Text()))
		}
	}()
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, os.Interrupt, syscall.SIGTERM)

	var (
		game        *Game
		gameErr     string
		cands       []candidate
		car         *candidate
		track       Tracker
		feel        Feel
		scanning    bool
		scanDone    = make(chan found, 1)
		nextGame    float64
		nextScan    float64
		nextCheck   float64
		nextStatus  float64
		testStart   = -1.0
		sentL       Effect
		sentR       Effect
		sentAt      = -10.0
		sentPad     *Pad
		buf         = make([]byte, matrixSize)
		label       string
		missedReads int
		toldMenu    bool
	)
	drop := func() {
		car, cands = nil, nil
		track = Tracker{}
		feel = Feel{}
		missedReads = 0
	}

	tick := time.NewTicker(time.Millisecond)
	for {
		select {
		case <-quit:
			if p := ctl.pad.Load(); p != nil {
				p.send(effectOff(), effectOff())
			}
			return
		case s := <-typed:
			if s == "t" {
				testStart = now()
			} else if n, err := strconv.Atoi(s); err == nil && n >= 0 && n < 64 {
				cfg.Slot = n
				drop()
				nextScan = 0
				say("Now following car slot %d.", n)
			}
		case f := <-scanDone:
			scanning = false
			if f.game != game || f.slot != cfg.Slot {
				break
			}
			cands = f.cands
			nextScan = now() + 8
			if logFile != nil {
				fmt.Fprintf(logFile, "%s scan: %d labels, %d transforms, %v\n", time.Now().Format("15:04:05"), f.hits, len(f.cands), f.took.Round(time.Millisecond))
			}
			if len(f.cands) > 0 {
				toldMenu = false
				say("Car data found. Start driving and the effects will switch on.")
			} else if !toldMenu {
				toldMenu = true
				say("No car loaded yet (normal in the menus). Checking again as you go.")
			}
		case <-tick.C:
		}
		t := now()

		if t >= nextCheck {
			nextCheck = t + 1
			old := cfg.Slot
			loadINI()
			if cfg.Slot != old {
				drop()
				nextScan = 0
			}
			if game != nil && !game.running() {
				say("Wreckfest closed.")
				game = nil // handle left open: a scan may still be using it
				drop()
			}
		}
		if game == nil && t >= nextGame {
			nextGame = t + 2
			g, err := openGame()
			if err != nil && err.Error() != gameErr {
				gameErr = err.Error()
				say("%s.", gameErr)
			}
			if g != nil {
				game, gameErr, toldMenu = g, "", false
				nextScan = t + 1
				say("Wreckfest found.")
			}
		}

		// Look for the car whenever we are not already following one.
		if game != nil && car == nil && !scanning && t >= nextScan {
			scanning = true
			g, slot := game, cfg.Slot
			go func() {
				began := time.Now()
				hits := scanLabels(g.regions(), g.readSome, []byte(fmt.Sprintf("carRootNode%02d", slot)), func() bool { return !g.running() })
				scanDone <- found{g, slot, findCandidates(g.read, hits), len(hits), time.Since(began)}
			}()
		}
		if game != nil && car == nil && len(cands) > 0 {
			if c, ok := pickMoving(game.read, cands); ok {
				car = &c
				say("Following your car (slot %d, offset %d). Effects on!", cfg.Slot, c.offset)
			}
		}

		var m Motion
		if game != nil && car != nil {
			pose, ok := Pose{}, false
			if game.read(car.addr(), buf) {
				pose, ok = parsePose(buf)
			}
			if ok {
				missedReads = 0
				track.Add(t, pose)
				m = track.Motion(t)
				if track.Frozen(t) > 6 {
					// Paused, or a new race has moved the car elsewhere.
					drop()
					nextScan = t
				}
			} else if missedReads++; missedReads > 100 {
				say("Race ended.")
				drop()
				nextScan = t + 2
			}
		}

		raw := ctl.pedal.Load()
		brake, gas := float64(raw>>8)/255, float64(raw&255)/255
		l, r := effectOff(), effectOff()
		switch {
		case testStart >= 0:
			l, r, label = testStep(t - testStart)
			if label == "" {
				testStart = -1
				say("Test finished.")
			}
		case game != nil:
			l, r, label = feel.Update(t, m, brake, gas, cfg)
		default:
			label = "waiting for Wreckfest"
		}

		// Send changes at once, plus a refresh each second in case Steam
		// or the game cleared the triggers.
		if p := ctl.pad.Load(); p != nil {
			if p != sentPad || ((l != sentL || r != sentR) && t-sentAt > 0.008) || t-sentAt > 1 {
				if p.send(l, r) == nil {
					sentL, sentR, sentPad = l, r, p
				}
				sentAt = t
			}
		}

		if t >= nextStatus {
			nextStatus = t + 0.15
			if m.Live {
				status(fmt.Sprintf("%3.0f km/h  slide %2.0f deg  brake %3.0f%%  gas %3.0f%%  %s", m.Speed*3.6, m.Slip, brake*100, gas*100, label))
			} else {
				status(fmt.Sprintf("brake %3.0f%%  gas %3.0f%%  %s", brake*100, gas*100, label))
			}
		}
	}
}

func testStep(t float64) (l, r Effect, label string) {
	off := effectOff()
	switch {
	case t < 3:
		return resist(flat(1, 7)), off, "TEST 1/4: brake (L2) should be stiff"
	case t < 6:
		return off, resist(flat(1, 7)), "TEST 2/4: throttle (R2) should be stiff"
	case t < 9:
		return off, buzz(flat(1, 5), 40), "TEST 3/4: hold R2 - it should buzz"
	case t < 12:
		e := buzz(flat(0, 8), 28)
		return e, e, "TEST 4/4: hold both - strong crash shake"
	}
	return off, off, ""
}
