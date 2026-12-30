package main

import (
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
)

func TestServer(t *testing.T) {
	u, err := newUI()
	if err != nil {
		t.Fatal(err)
	}
	get := func(url string) int {
		r, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		io.Copy(io.Discard, r.Body)
		return r.StatusCode
	}
	if get(u.url()) != 200 || get("http://"+u.addr+"/") != 403 || get("http://"+u.addr+"/?k=nope") != 403 {
		t.Fatal("access rules")
	}
	req, _ := http.NewRequest("GET", u.url(), nil)
	req.Host = "evil.example"
	if r, _ := http.DefaultClient.Do(req); r.StatusCode != 403 {
		t.Fatal("wrong host accepted")
	}
	post := strings.Replace(u.url(), "/?", "/do?", 1)
	if r, _ := http.Post(post, "application/json", strings.NewReader(`{"do":"set","key":"intensity","value":0.5}`)); r.StatusCode != 204 {
		t.Fatal(r.StatusCode)
	}
	if c := <-u.commands; c != (Command{"set", "intensity", .5}) {
		t.Fatal(c)
	}
}

// TestDemo runs the window with made-up driving, for design work:
//
//	DEMO=url.txt go test -run TestDemo -timeout 0
func TestDemo(t *testing.T) {
	out := os.Getenv("DEMO")
	if out == "" {
		t.Skip()
	}
	u, _ := newUI()
	os.WriteFile(out, []byte(u.url()), 0o600)
	cfg := defaultConfig()
	var f, pf Feel
	trying, began := "", 0.0
	for i := 0; ; i++ {
		now := float64(i) / 50
		for len(u.commands) > 0 {
			switch c := <-u.commands; c.Do {
			case "set":
				cfg.Set(c.Key, c.Value)
			case "reset":
				cfg = defaultConfig()
			case "try":
				trying, began, pf = c.Key, now, Feel{}
			}
		}
		m := Motion{Live: true, Speed: 24, Slip: 30}
		l, r, _ := f.Update(now, m, .35, .8, cfg)
		if trying != "" {
			ok := false
			if l, r, ok = preview(trying, &pf, now-began, 0, 0, cfg); !ok {
				trying = ""
			}
		}
		u.publish(State{Pad: "USB", Game: true, Car: true, Live: true, Kmh: 86, Brake: .35, Gas: .8, Left: l.view(), Right: r.view(), Trying: trying, Config: cfg.values()})
		time.Sleep(20 * time.Millisecond)
	}
}
