package main

import (
	"io"
	"log/slog"
)

// Logger is structured and content-free by construction: callers pass event names and numbers,
// never patron text. The request log (api.go) carries method, path and status only: no IP, no user agent.
type Logger struct{ l *slog.Logger }

func NewLogger(w io.Writer) Logger { return Logger{slog.New(slog.NewJSONHandler(w, nil))} }

func (l Logger) Info(event string, kv ...any) {
	l.l.Info(event, append([]any{"event", event}, kv...)...)
}

func (l Logger) Error(event string, kv ...any) {
	l.l.Error(event, append([]any{"event", event}, kv...)...)
}
