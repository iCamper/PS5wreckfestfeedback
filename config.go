package main

import (
	"strconv"
	"strings"
)

type Config struct {
	Slot                        int
	Brake, Throttle             float64
	Judder, Slide, Launch, Hits float64
	Air                         bool
	SlideStart, HitThreshold    float64
}

func defaultConfig() Config {
	return Config{0, 1, 1, 1, 1, 1, 1, true, 14, 28}
}

const defaultINI = `; WreckTriggers settings. Save this file and changes apply straight away.
; Strengths: 0 = off, 0.5 = half, 1 = normal, 2 = double.

brake_resistance    = 1
throttle_resistance = 1
hard_brake_judder   = 1
slide_buzz          = 1
launch_buzz         = 1
crash_kick          = 1

; Throttle goes slack while the car is in the air (1 = yes, 0 = no)
slack_in_air        = 1

; Sideways angle in degrees where the slide buzz starts. Lower = more sensitive.
slide_angle         = 14

; How hard a hit must be to kick the triggers. Lower = more sensitive.
crash_threshold     = 28

; Which car is yours. Always 0 in single player. Online it is your place
; in the lobby list when you joined, counting from 0.
player_slot         = 0
`

func parseConfig(text string) Config {
	c := defaultConfig()
	for _, line := range strings.Split(text, "\n") {
		if i := strings.IndexAny(line, ";#"); i >= 0 {
			line = line[:i]
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil || n != n {
			continue
		}
		s := clamp(n, 0, 3)
		switch strings.ToLower(strings.TrimSpace(strings.TrimPrefix(k, "\ufeff"))) {
		case "brake_resistance":
			c.Brake = s
		case "throttle_resistance":
			c.Throttle = s
		case "hard_brake_judder":
			c.Judder = s
		case "slide_buzz":
			c.Slide = s
		case "launch_buzz":
			c.Launch = s
		case "crash_kick":
			c.Hits = s
		case "slack_in_air":
			c.Air = n != 0
		case "slide_angle":
			c.SlideStart = clamp(n, 3, 60)
		case "crash_threshold":
			c.HitThreshold = clamp(n, 12, 300)
		case "player_slot":
			c.Slot = int(clamp(n, 0, 63))
		}
	}
	return c
}
