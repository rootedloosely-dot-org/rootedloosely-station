// Command station is the library try-it station's server: an I/O service that keeps one
// walk-up patron's session in memory, talks to an OpenAI-compatible model endpoint and an optional
// SearXNG instance, and serves the browser front end in web/.
//
// Config (environment): STATION_ADDR (default 127.0.0.1:8088), STATION_LLM_URL (default
// http://127.0.0.1:11434/v1), STATION_MODEL, STATION_SEARX_URL (optional), STATION_IDLE (default
// 5m), STATION_CAP (default 30m), STATION_COUNTERS (file for the four aggregate counters; empty
// keeps them in memory), STATION_SECURE=1 when served over https.
package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func envDur(log Logger, k string, def time.Duration) time.Duration {
	v := os.Getenv(k)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		log.Error("config_invalid", "key", k, "value", v)
		os.Exit(2)
	}
	return d
}

func main() {
	log := NewLogger(os.Stderr)
	model := os.Getenv("STATION_MODEL")
	if model == "" {
		log.Error("config_missing", "key", "STATION_MODEL")
		os.Exit(2)
	}
	counters, err := LoadCounters(os.Getenv("STATION_COUNTERS"))
	if err != nil {
		log.Error("counters_load_failed", "err", err.Error())
		os.Exit(1)
	}
	idle := envDur(log, "STATION_IDLE", 5*time.Minute)
	capd := envDur(log, "STATION_CAP", 30*time.Minute)
	srv := &Server{
		store:  NewStore(idle, capd, counters, log),
		llm:    &LLM{Base: env("STATION_LLM_URL", "http://127.0.0.1:11434/v1"), Model: model, HTTP: httpClient()},
		log:    log,
		Secure: os.Getenv("STATION_SECURE") == "1",
		// A browser may run its countdown on a fake clock only when the server was started for tests;
		// a URL alone must never be able to stop a kiosk session from timing out on screen.
		TestClock: os.Getenv("STATION_TEST_CLOCK") == "1",
	}
	if srv.TestClock {
		log.Error("test_clock_enabled", "key", "STATION_TEST_CLOCK", "note", "never set this on a station patrons use")
	}
	search, err := searchFromEnv()
	if err != nil {
		log.Error("config_invalid", "key", "STATION_SEARCH", "err", err.Error())
		os.Exit(2)
	}
	if search != nil {
		srv.search = search
	}
	addr := env("STATION_ADDR", "127.0.0.1:8088")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				srv.store.Sweep()
			}
		}
	}()

	hs := &http.Server{Addr: addr, Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := hs.Shutdown(sh); err != nil {
			log.Error("shutdown_failed", "err", err.Error())
		}
	}()
	log.Info("listening", "addr", addr, "search", searchName(srv.search), "idle_s", int(idle.Seconds()), "cap_s", int(capd.Seconds()))
	if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("serve_failed", "err", err.Error())
		os.Exit(1)
	}
	// Dropping live sessions on exit is deliberate: nothing about them is persisted.
	log.Info("stopped", "live_sessions_dropped", srv.store.Count())
}
