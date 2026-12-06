package main

// The museum's guestbook: visitors leave a short message that everyone can read.
// Messages are kept in guestbook.json next to the server program.
// Created By ArshiaRM

import (
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const (
	gbKeep      = 300              // messages kept
	gbShow      = 100              // messages sent to a visitor
	gbTextRunes = 300              // longest message
	gbEvery     = 20 * time.Second // one message per visitor in this time
	gbPerDay    = 15               // messages per visitor per day
)

type gbEntry struct {
	Name string `json:"n"`
	Text string `json:"t"`
	At   int64  `json:"at"`
}

type guestbook struct {
	mu    sync.Mutex
	path  string
	list  []gbEntry
	last  map[string]time.Time
	count map[string]int
	day   string
}

var GB *guestbook

func openGuestbook(dir string) *guestbook {
	g := &guestbook{path: filepath.Join(dir, "guestbook.json"), last: map[string]time.Time{}, count: map[string]int{}}
	if b, err := os.ReadFile(g.path); err == nil {
		if err := json.Unmarshal(b, &g.list); err != nil {
			log.Printf("guestbook: could not read %s: %v", g.path, err)
			g.list = nil
		}
	}
	log.Printf("guestbook: %d messages", len(g.list))
	return g
}

func (g *guestbook) save() {
	b, err := json.Marshal(g.list)
	if err != nil {
		return
	}
	tmp := g.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		log.Printf("guestbook: could not save: %v", err)
		return
	}
	if err := os.Rename(tmp, g.path); err != nil {
		_ = os.Remove(g.path)
		_ = os.Rename(tmp, g.path)
	}
}

// newest first
func (g *guestbook) recent() []gbEntry {
	n := len(g.list)
	out := make([]gbEntry, 0, gbShow)
	for i := n - 1; i >= 0 && len(out) < gbShow; i-- {
		out = append(out, g.list[i])
	}
	return out
}

func gbHeaders(w http.ResponseWriter) {
	// the museum app and the computer version open pages from other addresses, so allow them
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
}

func serveGuestbook(w http.ResponseWriter, r *http.Request) {
	gbHeaders(w)
	g := GB
	switch r.Method {
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		g.mu.Lock()
		b := mustJSON(map[string]interface{}{"ok": true, "list": g.recent(), "total": len(g.list)})
		g.mu.Unlock()
		_, _ = w.Write(b)
		return
	case http.MethodPost:
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var in struct {
		Name string `json:"name"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write(mustJSON(map[string]interface{}{"ok": false, "err": "bad"}))
		return
	}
	name, text := cleanText(in.Name, maxNameRunes), cleanText(in.Text, gbTextRunes)
	if name == "" || text == "" {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write(mustJSON(map[string]interface{}{"ok": false, "err": "empty"}))
		return
	}
	ip, now := clientIP(r), time.Now()
	g.mu.Lock()
	defer g.mu.Unlock()
	if d := now.Format("2006-01-02"); d != g.day {
		g.day, g.count = d, map[string]int{}
		for k, t := range g.last {
			if now.Sub(t) > gbEvery {
				delete(g.last, k)
			}
		}
	}
	if t, ok := g.last[ip]; ok && now.Sub(t) < gbEvery {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write(mustJSON(map[string]interface{}{"ok": false, "err": "slow"}))
		return
	}
	if g.count[ip] >= gbPerDay {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write(mustJSON(map[string]interface{}{"ok": false, "err": "day"}))
		return
	}
	g.last[ip] = now
	g.count[ip]++
	g.list = append(g.list, gbEntry{Name: name, Text: text, At: now.Unix()})
	if len(g.list) > gbKeep {
		g.list = append([]gbEntry(nil), g.list[len(g.list)-gbKeep:]...)
	}
	g.save()
	log.Printf("guestbook: new message from %s (%s)", name, ip)
	_, _ = w.Write(mustJSON(map[string]interface{}{"ok": true, "list": g.recent(), "total": len(g.list)}))
}
