package main

import (
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"time"
)

//go:embed ui.html
var page []byte

// State is everything the settings window shows.
type State struct {
	Pad      string             `json:"pad"` // "", "USB" or "Bluetooth"
	PadError string             `json:"padError"`
	Game     bool               `json:"game"`
	GameErr  string             `json:"gameError"`
	Car      bool               `json:"car"`
	Live     bool               `json:"live"`
	Kmh      int                `json:"kmh"`
	Brake    float64            `json:"brake"`
	Gas      float64            `json:"gas"`
	Left     EffectView         `json:"left"`
	Right    EffectView         `json:"right"`
	Trying   string             `json:"trying"`
	SaveErr  bool               `json:"saveError"`
	Config   map[string]float64 `json:"config"`
}

// Command is something clicked in the settings window.
type Command struct {
	Do    string  `json:"do"` // set, try or reset
	Key   string  `json:"key"`
	Value float64 `json:"value"`
}

// UI serves the settings window. It listens only on this computer, and only
// answers requests that carry the secret made fresh at each start.
type UI struct {
	addr, secret string
	state        atomic.Pointer[[]byte]
	commands     chan Command
	viewers      atomic.Int32
	everOpened   atomic.Bool
	closedAt     atomic.Int64 // unix ms when the page said goodbye; 0 = not
}

func newUI() (*UI, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	u := &UI{addr: ln.Addr().String(), secret: hex.EncodeToString(b), commands: make(chan Command, 256)}
	u.publish(State{})
	go http.Serve(ln, u)
	return u, nil
}

func (u *UI) url() string { return "http://" + u.addr + "/?k=" + u.secret }

func (u *UI) publish(s State) {
	b, err := json.Marshal(s)
	if err == nil {
		u.state.Store(&b)
	}
}

// closed reports that the window was shut, rather than just refreshed.
func (u *UI) closed() bool {
	at := u.closedAt.Load()
	return at != 0 && u.viewers.Load() == 0 && time.Now().UnixMilli()-at > 2000
}

func (u *UI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != u.addr || subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("k")), []byte(u.secret)) != 1 {
		http.Error(w, "Not allowed", http.StatusForbidden)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	switch {
	case r.Method == "GET" && r.URL.Path == "/":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; connect-src 'self'; img-src data:; frame-ancestors 'none'")
		w.Write(page)
	case r.Method == "GET" && r.URL.Path == "/events":
		u.events(w, r)
	case r.Method == "POST" && r.URL.Path == "/do":
		var c Command
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&c) != nil {
			http.Error(w, "Bad request", http.StatusBadRequest)
			return
		}
		select {
		case u.commands <- c:
		default:
		}
		w.WriteHeader(http.StatusNoContent)
	case r.Method == "POST" && r.URL.Path == "/bye":
		u.closedAt.Store(time.Now().UnixMilli())
		w.WriteHeader(http.StatusNoContent)
	default:
		http.NotFound(w, r)
	}
}

func (u *UI) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	u.viewers.Add(1)
	u.everOpened.Store(true)
	u.closedAt.Store(0)
	defer u.viewers.Add(-1)
	tick := time.NewTicker(80 * time.Millisecond)
	defer tick.Stop()
	var last *[]byte
	for {
		if s := u.state.Load(); s != last {
			last = s
			if _, err := fmt.Fprintf(w, "data: %s\n\n", *s); err != nil {
				return
			}
			fl.Flush()
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}
