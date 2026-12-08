package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// countersFile is the whole of what the station writes to disk: four whole numbers, never text.
type countersFile struct {
	Sessions       int64 `json:"sessions"`
	TotalSeconds   int64 `json:"total_seconds"`
	Questions      int64 `json:"questions"`
	DetailsKeptOut int64 `json:"details_kept_out"`
}

// Counters is the aggregate record. Path "" keeps it in memory only.
type Counters struct {
	mu   sync.Mutex
	path string
	v    countersFile
}

// LoadCounters reads the counters file; a missing file starts at zero, any other failure is returned.
func LoadCounters(path string) (*Counters, error) {
	c := &Counters{path: path}
	if path == "" {
		return c, nil
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read counters: %w", err)
	}
	if err := json.Unmarshal(b, &c.v); err != nil {
		return nil, fmt.Errorf("parse counters %s: %w", path, err)
	}
	return c, nil
}

// Add folds one finished session in and persists.
func (c *Counters) Add(dur time.Duration, questions, keptOut int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.v.Sessions++
	c.v.TotalSeconds += int64(dur.Seconds())
	c.v.Questions += int64(questions)
	c.v.DetailsKeptOut += int64(keptOut)
	return c.saveLocked()
}

// Snapshot returns a copy safe to marshal.
func (c *Counters) Snapshot() countersFile {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.v
}

func (c *Counters) saveLocked() error {
	if c.path == "" {
		return nil
	}
	b, err := json.Marshal(c.v)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(c.path), ".counters-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), c.path)
}
