// WreckTriggers gives Wreckfest (2018, PC) adaptive triggers on a PS5 controller.
package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"
)

var (
	start   = time.Now()
	logFile *os.File
)

func now() float64 { return time.Since(start).Seconds() }

func logf(f string, a ...any) {
	if logFile != nil {
		fmt.Fprintf(logFile, "%s %s\n", time.Now().Format("15:04:05"), fmt.Sprintf(f, a...))
	}
}

type pair struct{ l, r Effect }

// controller looks after the connection in the background, so a slow
// Bluetooth link never holds up the rest.
type controller struct {
	link  atomic.Pointer[string]
	err   atomic.Pointer[string]
	pedal atomic.Uint32
	want  atomic.Pointer[pair]
}

func text(p *atomic.Pointer[string]) string {
	if s := p.Load(); s != nil {
		return *s
	}
	return ""
}

func set(p *atomic.Pointer[string], s string) { p.Store(&s) }

func (c *controller) keepOpen() {
	for {
		p, err := openPad()
		if err != nil {
			why := ""
			if err != errNoPad {
				why = err.Error()
			}
			if why != "" && why != text(&c.err) {
				logf("controller: %s", why)
			}
			set(&c.err, why)
			time.Sleep(time.Second)
			continue
		}
		link := "USB"
		if p.bluetooth {
			link = "Bluetooth"
		}
		logf("controller: connected by %s (in %d, out %d)", link, p.inLen, p.outLen)
		set(&c.err, "")
		set(&c.link, link)

		stop, stopped := make(chan struct{}), make(chan struct{})
		go func() { c.sendLoop(p, stop); close(stopped) }()
		buf := make([]byte, p.inLen)
		for {
			n, err := p.read(buf)
			if err != nil {
				logf("controller: disconnected (%v)", err)
				break
			}
			if l, r, ok := pedals(buf[:n]); ok {
				c.pedal.Store(uint32(l*255+.5)<<8 | uint32(r*255+.5))
			}
		}
		set(&c.link, "")
		c.pedal.Store(0)
		close(stop)
		<-stopped
		p.close()
		time.Sleep(300 * time.Millisecond)
	}
}

// sendLoop sends changes promptly, plus a refresh each second in case Steam
// or the game cleared the triggers.
func (c *controller) sendLoop(p *Pad, stop chan struct{}) {
	gap := 8 * time.Millisecond
	if p.bluetooth {
		gap = 16 * time.Millisecond
	}
	tick := time.NewTicker(gap)
	defer tick.Stop()
	var last pair
	var at time.Time
	failed := false
	for {
		select {
		case <-stop:
			return
		case <-tick.C:
		}
		w := c.want.Load()
		if w == nil || (*w == last && time.Since(at) < time.Second) {
			continue
		}
		at = time.Now()
		err := p.send(w.l, w.r)
		if err == nil {
			last = *w
		} else if !failed {
			logf("controller: could not send an effect (%v)", err)
		}
		failed = err != nil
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
		messageBox("WreckTriggers is already open. Look for its window on the taskbar.")
		return
	}
	exe, _ := os.Executable()
	dir := filepath.Dir(exe)
	logFile, _ = os.Create(filepath.Join(dir, "WreckTriggers.log"))
	logf("WreckTriggers %s", version)

	ui, err := newUI()
	if err != nil {
		messageBox("WreckTriggers could not start its settings window: " + err.Error())
		return
	}

	iniPath := filepath.Join(dir, "WreckTriggers.ini")
	cfg := defaultConfig()
	var iniTime time.Time
	loadINI := func() {
		st, err := os.Stat(iniPath)
		if err != nil || st.ModTime().Equal(iniTime) {
			return
		}
		if b, err := os.ReadFile(iniPath); err == nil {
			iniTime = st.ModTime()
			cfg = parseConfig(string(b))
		}
	}
	saveErr := false
	saveINI := func() {
		err := os.WriteFile(iniPath, []byte(cfg.render()), 0o644)
		if err != nil && !saveErr {
			logf("could not save settings: %v", err)
		}
		saveErr = err != nil
		if st, err := os.Stat(iniPath); err == nil {
			iniTime = st.ModTime()
		}
	}
	loadINI()
	if iniTime.IsZero() {
		saveINI()
	}

	ctl := &controller{}
	ctl.want.Store(&pair{effectOff(), effectOff()})
	go ctl.keepOpen()

	ended := make(chan struct{}, 1)
	openWindow(ui.url(), ended)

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
		nextState   float64
		saveAt      = math.Inf(1)
		trying      string
		tryStart    float64
		tryFeel     Feel
		buf         = make([]byte, matrixSize)
		missedReads int
		triedOther  bool
		quit        bool
	)
	drop := func() {
		car, cands = nil, nil
		track = Tracker{}
		feel = Feel{}
		missedReads = 0
	}
	useSlot := func(old int) {
		if cfg.Slot != old {
			drop()
			nextScan = 0
		}
	}

	tick := time.NewTicker(time.Millisecond)
	for !quit {
		select {
		case <-ended:
			quit = true
		case c := <-ui.commands:
			old := cfg.Slot
			switch c.Do {
			case "set":
				if cfg.Set(c.Key, c.Value) {
					saveAt = now() + 0.4
				}
			case "reset":
				cfg = defaultConfig()
				saveAt = now()
			case "try":
				trying, tryStart, tryFeel = c.Key, now(), Feel{}
			}
			useSlot(old)
		case f := <-scanDone:
			scanning = false
			if f.game != game || f.slot != cfg.Slot {
				break
			}
			cands = f.cands
			nextScan = now() + 8
			logf("scan: %d labels, %d transforms, %v", f.hits, len(f.cands), f.took.Round(time.Millisecond))
		case <-tick.C:
		}
		t := now()

		if t >= saveAt {
			saveAt = math.Inf(1)
			saveINI()
		}
		if t >= nextCheck {
			nextCheck = t + 1
			if math.IsInf(saveAt, 1) {
				old := cfg.Slot
				loadINI()
				useSlot(old)
			}
			if game != nil && !game.running() {
				logf("game: closed")
				game = nil // handle left open: a scan may still be using it
				drop()
			}
			if ui.closed() {
				quit = true
			}
			// If the window never appeared, try the normal browser, then give up
			// rather than run unseen.
			if !ui.everOpened.Load() {
				if t > 25 && !triedOther {
					triedOther = true
					logf("window did not open, trying the default browser")
					openBrowser(ui.url())
				} else if t > 60 {
					ctl.want.Store(&pair{effectOff(), effectOff()})
					messageBox("WreckTriggers could not open its settings window. It needs Microsoft Edge, Chrome or another browser.")
					quit = true
				}
			}
		}
		if game == nil && t >= nextGame {
			nextGame = t + 2
			g, err := openGame()
			gameErr = ""
			if err != nil {
				gameErr = err.Error()
			}
			if g != nil {
				game = g
				nextScan = t + 1
				logf("game: found")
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
				logf("following car slot %d, offset %d", cfg.Slot, c.offset)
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
				logf("race ended")
				drop()
				nextScan = t + 2
			}
		}

		raw := ctl.pedal.Load()
		brake, gas := float64(raw>>8)/255, float64(raw&255)/255
		l, r := effectOff(), effectOff()
		if game != nil {
			l, r, _ = feel.Update(t, m, brake, gas, cfg)
		}
		if trying != "" {
			ok := false
			if l, r, ok = preview(trying, &tryFeel, t-tryStart, brake, gas, cfg); !ok {
				trying = ""
			}
		}
		if w := ctl.want.Load(); w.l != l || w.r != r {
			ctl.want.Store(&pair{l, r})
		}

		if t >= nextState {
			nextState = t + 0.08
			ui.publish(State{
				Pad: text(&ctl.link), PadError: text(&ctl.err),
				Game: game != nil, GameErr: gameErr, Car: car != nil, Live: m.Live,
				Kmh: int(m.Speed*3.6 + .5), Brake: brake, Gas: gas,
				Left: l.view(), Right: r.view(), Trying: trying, SaveErr: saveErr,
				Config: cfg.values(),
			})
		}
	}

	if !math.IsInf(saveAt, 1) {
		saveINI()
	}
	ctl.want.Store(&pair{effectOff(), effectOff()})
	time.Sleep(150 * time.Millisecond) // let the triggers go loose
	logf("closed")
}
