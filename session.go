package main

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"
)

// Why a session ended.
const (
	EndByPatron = "end"
	EndIdle     = "idle"
	EndCap      = "cap"
)

var (
	ErrNoSession = errors.New("no session cookie")
	ErrNotFound  = errors.New("session ended or unknown")
)

// Msg is one turn of the conversation.
type Msg struct {
	Role    string   `json:"role"` // user | assistant
	Text    string   `json:"text"`
	Sources []Source `json:"sources,omitempty"`
	Uncited bool     `json:"uncited,omitempty"` // grounded answer cited nothing; Sources lists all retrieved
	Sent    string   `json:"sent,omitempty"`    // the exact query that left, for grounded exchanges
	Mode    string   `json:"mode"`
}

// Source is one search result an answer drew on.
type Source struct {
	N     int    `json:"n"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// Pending is a grounded-search question waiting for the patron to choose what leaves.
type Pending struct {
	ID       string `json:"id"`
	Original string `json:"original"`
	Cleaned  string `json:"cleaned"`
	Removed  int    `json:"removed"` // regex redactions in Cleaned
	Rewrote  bool   `json:"rewrote"` // the local model rewrote it
}

// Session is everything the server holds about one patron. It lives only in this process's memory.
// Every patron-visible field must appear in heldItems (held.go); a test enforces it.
type Session struct {
	ID         string
	Lang       string
	Mode       string
	Started    time.Time
	LastActive time.Time
	Messages   []Msg
	Pending    *Pending
	Questions  int
	KeptOut    int
	mu         sync.Mutex
}

// Store holds live sessions. Nothing here is ever written to disk.
type Store struct {
	mu       sync.Mutex
	live     map[string]*Session
	idle     time.Duration
	cap      time.Duration
	now      func() time.Time
	counters *Counters
	log      Logger
}

func NewStore(idle, cap time.Duration, c *Counters, log Logger) *Store {
	return &Store{live: map[string]*Session{}, idle: idle, cap: cap, now: time.Now, counters: c, log: log}
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// Start opens a fresh session with a new random id.
func (s *Store) Start(lang string) (*Session, error) {
	id, err := newID()
	if err != nil {
		s.log.Error("session_id_failed", "err", err.Error())
		return nil, err
	}
	if lang != "es" {
		lang = "en"
	}
	now := s.now()
	se := &Session{ID: id, Lang: lang, Mode: "searchless", Started: now, LastActive: now}
	s.mu.Lock()
	s.live[id] = se
	s.mu.Unlock()
	s.log.Info("session_start")
	return se, nil
}

// Get returns the live session, ending it first if its idle time or absolute cap has passed.
func (s *Store) Get(id string) (*Session, error) {
	if id == "" {
		return nil, ErrNoSession
	}
	s.mu.Lock()
	se, ok := s.live[id]
	s.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	if why := s.expired(se); why != "" {
		s.End(id, why)
		return nil, ErrNotFound
	}
	return se, nil
}

func (s *Store) expired(se *Session) string {
	now := s.now()
	se.mu.Lock()
	defer se.mu.Unlock()
	if now.Sub(se.Started) >= s.cap {
		return EndCap
	}
	if now.Sub(se.LastActive) >= s.idle {
		return EndIdle
	}
	return ""
}

// Touch records real activity.
func (s *Store) Touch(se *Session) {
	se.mu.Lock()
	se.LastActive = s.now()
	se.mu.Unlock()
}

// Remaining reports whole seconds until idle expiry and until the absolute cap.
func (s *Store) Remaining(se *Session) (idle, cap int) {
	now := s.now()
	se.mu.Lock()
	defer se.mu.Unlock()
	return secs(s.idle - now.Sub(se.LastActive)), secs(s.cap - now.Sub(se.Started))
}

func secs(d time.Duration) int {
	if d < 0 {
		return 0
	}
	return int((d + time.Second - 1) / time.Second)
}

// End drops the session. Only numbers survive, in the counters.
func (s *Store) End(id, why string) {
	s.mu.Lock()
	se, ok := s.live[id]
	delete(s.live, id)
	s.mu.Unlock()
	if !ok {
		return
	}
	se.mu.Lock()
	dur := s.now().Sub(se.Started)
	q, k := se.Questions, se.KeptOut
	se.Messages, se.Pending = nil, nil
	se.mu.Unlock()
	if err := s.counters.Add(dur, q, k); err != nil {
		s.log.Error("counters_write_failed", "err", err.Error())
	}
	s.log.Info("session_end", "why", why, "seconds", int(dur.Seconds()), "questions", q)
}

// Sweep ends every expired session. The janitor calls it once a second.
func (s *Store) Sweep() int {
	s.mu.Lock()
	ids := make([]string, 0, len(s.live))
	all := make([]*Session, 0, len(s.live))
	for id, se := range s.live {
		ids = append(ids, id)
		all = append(all, se)
	}
	s.mu.Unlock()
	n := 0
	for i, se := range all {
		if why := s.expired(se); why != "" {
			s.End(ids[i], why)
			n++
		}
	}
	return n
}

// Count is the number of live sessions.
func (s *Store) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.live)
}
