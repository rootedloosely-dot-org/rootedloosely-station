package main

import "time"

// heldFields maps every Session field to the key the "What we hold on you" panel shows it under.
// TestHeldCoversEverySessionField fails when a field is added to Session without a key here, so the
// panel cannot drift from what the server really keeps.
var heldFields = map[string]string{
	"ID":         "session_id",
	"Lang":       "language",
	"Mode":       "mode",
	"Started":    "started",
	"LastActive": "last_active",
	"Messages":   "conversation",
	"Pending":    "pending_search",
	"Questions":  "questions",
	"KeptOut":    "kept_out",
}

// notHeld are the things patrons expect a website to keep that this server does not.
var notHeld = []string{"ip_address", "user_agent", "account", "device_id", "other_cookies", "query_log"}

type heldItem struct {
	Key   string `json:"key"`
	Value any    `json:"value"`
}

type heldView struct {
	Held    []heldItem `json:"held"`
	NotHeld []string   `json:"notHeld"`
	Idle    int        `json:"idleSeconds"`
	Cap     int        `json:"capSeconds"`
}

// held reads the live session and returns exactly what is in memory for it right now.
func (s *Store) held(se *Session) heldView {
	idle, cap := s.Remaining(se)
	se.mu.Lock()
	defer se.mu.Unlock()
	msgs := make([]Msg, len(se.Messages))
	copy(msgs, se.Messages)
	var pending any
	if se.Pending != nil {
		p := *se.Pending
		pending = p
	}
	return heldView{
		Held: []heldItem{
			{"session_id", se.ID},
			{"language", se.Lang},
			{"mode", se.Mode},
			{"started", se.Started.UTC().Format(time.RFC3339)},
			{"last_active", se.LastActive.UTC().Format(time.RFC3339)},
			{"conversation", msgs},
			{"pending_search", pending},
			{"questions", se.Questions},
			{"kept_out", se.KeptOut},
		},
		NotHeld: notHeld,
		Idle:    idle,
		Cap:     cap,
	}
}
