package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/jmwri/flockdeck/internal/store"
)

// handover is what a restarting host leaves for the one that follows it, so
// that open pages reconnect by themselves: the same address and token. It is
// read once, from a 0600 file in the state directory.
type handover struct {
	Addr  string `json:"addr"`
	Token string `json:"token"`
}

const handoverFile = "restart.json"

const handoverLasts = time.Minute

func writeHandover(dir string, h handover) error {
	b, err := json.Marshal(h)
	if err != nil {
		return err
	}
	return store.WriteAtomic(filepath.Join(dir, handoverFile), b)
}

// takeHandover reads and removes the handover. A stale one is no use: the
// token of a host long gone should not come back.
func takeHandover(dir string) (handover, bool) {
	path := filepath.Join(dir, handoverFile)
	fi, err := os.Stat(path)
	if err != nil {
		return handover{}, false
	}
	b, err := os.ReadFile(path)
	if os.Remove(path) != nil || err != nil || time.Since(fi.ModTime()) > handoverLasts {
		return handover{}, false
	}
	var h handover
	if json.Unmarshal(b, &h) != nil || h.Addr == "" || len(h.Token) < 32 {
		return handover{}, false
	}
	return h, true
}
