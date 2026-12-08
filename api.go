package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

//go:embed web
var webFS embed.FS

const (
	cookieName  = "station_sid"
	maxQuestion = 1000
	maxOutgoing = 300
	maxBody     = 16 << 10
	maxHits     = 5
)

// Server wires the store to the model and search endpoints.
type Server struct {
	store  *Store
	llm    *LLM
	search Searcher // nil when grounded search is not configured
	log    Logger
	// Secure marks the cookie Secure; set when the station is served over https (tunnel).
	Secure    bool
	TestClock bool
}

type apiError struct {
	Status int
	Code   string
}

func (e apiError) Error() string { return e.Code }

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic(err)
	}
	mux.Handle("GET /", http.FileServerFS(sub))
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /api/counters", s.counters)
	mux.HandleFunc("GET /api/state", s.state)
	mux.HandleFunc("POST /api/start", s.start)
	mux.HandleFunc("POST /api/end", s.session(s.end, false))
	mux.HandleFunc("POST /api/activity", s.session(s.activity, true))
	mux.HandleFunc("POST /api/lang", s.session(s.lang, true))
	mux.HandleFunc("POST /api/mode", s.session(s.mode, true))
	mux.HandleFunc("POST /api/ask", s.session(s.ask, true))
	mux.HandleFunc("POST /api/send", s.session(s.send, true))
	mux.HandleFunc("GET /api/held", s.session(s.heldHandler, false))
	return s.wrap(mux)
}

// wrap adds headers and the request log (method, path, status; nothing about the caller).
func (s *Server) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if r.Method != http.MethodGet && r.Header.Get("X-Station") != "1" {
			s.log.Error("request_refused", "why", "missing_x_station", "method", r.Method, "path", r.URL.Path)
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
			return
		}
		rec := &statusRec{ResponseWriter: w, code: 200}
		start := time.Now()
		next.ServeHTTP(rec, r)
		if strings.HasPrefix(r.URL.Path, "/api/") || rec.code >= 400 {
			s.log.Info("request", "method", r.Method, "path", r.URL.Path, "status", rec.code, "ms", time.Since(start).Milliseconds())
		}
	})
}

type statusRec struct {
	http.ResponseWriter
	code int
}

func (r *statusRec) WriteHeader(c int) { r.code = c; r.ResponseWriter.WriteHeader(c) }

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) fail(w http.ResponseWriter, e apiError, cause error) {
	if cause != nil {
		s.log.Error("api_error", "code", e.Code, "status", e.Status, "err", cause.Error())
	}
	writeJSON(w, e.Status, map[string]string{"error": e.Code})
}

func (s *Server) setCookie(w http.ResponseWriter, id string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: s.Secure, MaxAge: maxAge})
}

type handler func(w http.ResponseWriter, r *http.Request, se *Session)

// session resolves the cookie to a live session (ending it first if expired). touch marks the call as activity.
func (s *Server) session(h handler, touch bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var id string
		if c, err := r.Cookie(cookieName); err == nil {
			id = c.Value
		}
		se, err := s.store.Get(id)
		switch {
		case errors.Is(err, ErrNoSession):
			s.fail(w, apiError{http.StatusUnauthorized, "no_session"}, nil)
			return
		case err != nil:
			s.setCookie(w, "", -1)
			s.fail(w, apiError{http.StatusGone, "ended"}, nil)
			return
		}
		if touch {
			s.store.Touch(se)
		}
		h(w, r, se)
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

type stateView struct {
	Active          bool     `json:"active"`
	Lang            string   `json:"lang,omitempty"`
	Mode            string   `json:"mode,omitempty"`
	Idle            int      `json:"idleSeconds,omitempty"`
	IdleTotal       int      `json:"idleTotal"`
	Cap             int      `json:"capSeconds,omitempty"`
	SearchAvailable bool     `json:"searchAvailable"`
	TestClock       bool     `json:"testClock,omitempty"`
	SearchName      string   `json:"searchName,omitempty"`
	Messages        []Msg    `json:"messages,omitempty"`
	Pending         *Pending `json:"pending,omitempty"`
}

func (s *Server) stateOf(se *Session) stateView {
	idle, cap := s.store.Remaining(se)
	se.mu.Lock()
	defer se.mu.Unlock()
	v := stateView{Active: true, Lang: se.Lang, Mode: se.Mode, Idle: idle, IdleTotal: int(s.store.idle.Seconds()), Cap: cap, SearchAvailable: s.search != nil, TestClock: s.TestClock, SearchName: s.searchLabel()}
	v.Messages = append([]Msg(nil), se.Messages...)
	if se.Pending != nil {
		p := *se.Pending
		v.Pending = &p
	}
	return v
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	var id string
	if c, err := r.Cookie(cookieName); err == nil {
		id = c.Value
	}
	se, err := s.store.Get(id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			s.setCookie(w, "", -1)
		}
		writeJSON(w, http.StatusOK, stateView{Active: false, SearchAvailable: s.search != nil, TestClock: s.TestClock, SearchName: s.searchLabel()})
		return
	}
	writeJSON(w, http.StatusOK, s.stateOf(se))
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lang string `json:"lang"`
	}
	if err := readJSON(w, r, &in); err != nil {
		s.fail(w, apiError{http.StatusBadRequest, "bad_request"}, err)
		return
	}
	if c, err := r.Cookie(cookieName); err == nil {
		s.store.End(c.Value, EndByPatron) // a new patron never inherits an old session
	}
	se, err := s.store.Start(in.Lang)
	if err != nil {
		s.fail(w, apiError{http.StatusInternalServerError, "internal"}, err)
		return
	}
	s.setCookie(w, se.ID, 0)
	writeJSON(w, http.StatusOK, s.stateOf(se))
}

func (s *Server) end(w http.ResponseWriter, r *http.Request, se *Session) {
	s.store.End(se.ID, EndByPatron)
	s.setCookie(w, "", -1)
	writeJSON(w, http.StatusOK, map[string]bool{"ended": true})
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request, se *Session) {
	idle, cap := s.store.Remaining(se)
	writeJSON(w, http.StatusOK, map[string]int{"idleSeconds": idle, "capSeconds": cap})
}

func (s *Server) lang(w http.ResponseWriter, r *http.Request, se *Session) {
	var in struct {
		Lang string `json:"lang"`
	}
	if err := readJSON(w, r, &in); err != nil || (in.Lang != "en" && in.Lang != "es") {
		s.fail(w, apiError{http.StatusBadRequest, "bad_request"}, err)
		return
	}
	se.mu.Lock()
	se.Lang = in.Lang
	se.mu.Unlock()
	writeJSON(w, http.StatusOK, s.stateOf(se))
}

func (s *Server) mode(w http.ResponseWriter, r *http.Request, se *Session) {
	var in struct {
		Mode string `json:"mode"`
	}
	if err := readJSON(w, r, &in); err != nil || (in.Mode != "searchless" && in.Mode != "grounded") {
		s.fail(w, apiError{http.StatusBadRequest, "bad_request"}, err)
		return
	}
	if in.Mode == "grounded" && s.search == nil {
		s.fail(w, apiError{http.StatusConflict, "search_not_configured"}, nil)
		return
	}
	se.mu.Lock()
	se.Mode = in.Mode
	se.Pending = nil
	se.mu.Unlock()
	writeJSON(w, http.StatusOK, s.stateOf(se))
}

func (s *Server) heldHandler(w http.ResponseWriter, r *http.Request, se *Session) {
	writeJSON(w, http.StatusOK, s.store.held(se))
}

func (s *Server) counters(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.counters.Snapshot())
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	out := map[string]string{"model": "ok", "search": "not_configured"}
	code := http.StatusOK
	if err := s.llm.Ping(ctx); err != nil {
		s.log.Error("health_model_down", "err", err.Error())
		out["model"], code = "down", http.StatusServiceUnavailable
	}
	if s.search != nil {
		out["search"] = "ok"
		if err := s.search.Ping(ctx); err != nil {
			s.log.Error("health_search_down", "err", err.Error())
			out["search"], code = "down", http.StatusServiceUnavailable
		}
	}
	writeJSON(w, code, out)
}

type askIn struct {
	Question string `json:"question"`
}

// ask answers at once in searchless mode; in grounded mode it only prepares the preview. Nothing
// leaves the building until /api/send.
func (s *Server) ask(w http.ResponseWriter, r *http.Request, se *Session) {
	var in askIn
	if err := readJSON(w, r, &in); err != nil {
		s.fail(w, apiError{http.StatusBadRequest, "bad_request"}, err)
		return
	}
	q := strings.TrimSpace(in.Question)
	if q == "" || utf8.RuneCountInString(q) > maxQuestion {
		s.fail(w, apiError{http.StatusBadRequest, "bad_question"}, nil)
		return
	}
	se.mu.Lock()
	mode, lang := se.Mode, se.Lang
	history := append([]Msg(nil), se.Messages...)
	se.mu.Unlock()

	ctx, cancel := context.WithTimeout(r.Context(), 170*time.Second)
	defer cancel()

	crisis := crisisMatch(q)
	if mode == "grounded" && !crisis {
		s.prepare(ctx, w, se, q)
		return
	}
	ans, err := s.llm.Answer(ctx, lang, history, q)
	if err != nil {
		if !crisis {
			s.fail(w, apiError{http.StatusBadGateway, "model_failed"}, err)
			return
		}
		s.log.Error("crisis_model_failed", "err", err.Error())
		ans = ""
	}
	if crisis {
		s.log.Info("crisis_referral")
		ans = strings.TrimSpace(crisisLine(lang) + "\n\n" + ans)
	}
	if !s.record(se, q, ans) {
		s.log.Error("late_response_dropped")
		s.fail(w, apiError{http.StatusGone, "ended"}, nil)
		return
	}
	writeJSON(w, http.StatusOK, s.stateOf(se))
}

func (s *Server) prepare(ctx context.Context, w http.ResponseWriter, se *Session, q string) {
	stripped, n1 := Clean(q)
	cleaned, removed, rewrote, rewriteFailed := stripped, n1, false, false
	if rw, err := s.llm.Rewrite(ctx, stripped); err != nil {
		s.log.Error("rewrite_failed", "err", err.Error())
		rewriteFailed = true
	} else {
		rw = strings.TrimSpace(strings.Trim(rw, "\"'`"))
		rw = strings.Join(strings.Fields(rw), " ")
		if rw != "" && utf8.RuneCountInString(rw) <= maxOutgoing {
			again, n2 := Clean(rw)
			cleaned, removed, rewrote = again, n1+n2, true
		} else {
			s.log.Error("rewrite_rejected", "runes", utf8.RuneCountInString(rw))
			rewriteFailed = true
		}
	}
	id, err := newID()
	if err != nil {
		s.fail(w, apiError{http.StatusInternalServerError, "internal"}, err)
		return
	}
	p := &Pending{ID: id, Original: q, Cleaned: cleaned, Removed: removed, Rewrote: rewrote}
	if _, err := s.store.Get(se.ID); err != nil {
		s.log.Error("late_response_dropped")
		s.fail(w, apiError{http.StatusGone, "ended"}, nil)
		return
	}
	se.mu.Lock()
	se.Pending = p
	se.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"pending": p, "rewriteFailed": rewriteFailed})
}

var citeRe = regexp.MustCompile(`\[(\d{1,2})\]`)

type sendIn struct {
	ID     string `json:"id"`
	Choice string `json:"choice"` // asis | cleaned | edited
	Query  string `json:"query"`  // the text the patron saw; must match for asis and cleaned
}

// send releases exactly the previewed text to the search endpoint, then answers from the results.
func (s *Server) send(w http.ResponseWriter, r *http.Request, se *Session) {
	var in sendIn
	if err := readJSON(w, r, &in); err != nil {
		s.fail(w, apiError{http.StatusBadRequest, "bad_request"}, err)
		return
	}
	if s.search == nil {
		s.fail(w, apiError{http.StatusConflict, "search_not_configured"}, nil)
		return
	}
	se.mu.Lock()
	p := se.Pending
	lang := se.Lang
	var pp Pending
	if p != nil {
		pp = *p
	}
	se.mu.Unlock()
	if p == nil || pp.ID != in.ID {
		s.fail(w, apiError{http.StatusConflict, "no_pending"}, nil)
		return
	}
	var out string
	switch in.Choice {
	case "asis":
		out = pp.Original
	case "cleaned":
		out = pp.Cleaned
	case "edited":
		out = strings.TrimSpace(in.Query)
	default:
		s.fail(w, apiError{http.StatusBadRequest, "bad_choice"}, nil)
		return
	}
	if in.Choice != "edited" && in.Query != out {
		s.fail(w, apiError{http.StatusConflict, "preview_mismatch"}, nil)
		return
	}
	if out == "" || utf8.RuneCountInString(out) > maxOutgoing {
		s.fail(w, apiError{http.StatusBadRequest, "bad_query"}, nil)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 170*time.Second)
	defer cancel()
	hits, err := s.search.Search(ctx, out, maxHits)
	if err != nil {
		s.fail(w, apiError{http.StatusBadGateway, "search_failed"}, err)
		return
	}
	if len(hits) == 0 {
		s.fail(w, apiError{http.StatusUnprocessableEntity, "no_results"}, nil)
		return
	}
	src := make([]Source, 0, len(hits))
	snip := make([]string, 0, len(hits))
	for _, h := range hits {
		if !citable(h.URL) {
			s.log.Error("source_dropped", "why", "not_http_with_host")
			continue
		}
		src = append(src, Source{N: len(src) + 1, Title: h.Title, URL: h.URL})
		snip = append(snip, h.Content)
	}
	if len(src) == 0 {
		s.fail(w, apiError{http.StatusUnprocessableEntity, "no_results"}, nil)
		return
	}
	ans, err := s.llm.Grounded(ctx, lang, pp.Original, src, snip)
	if err != nil {
		s.fail(w, apiError{http.StatusBadGateway, "model_failed"}, err)
		return
	}
	cited := map[int]bool{}
	for _, m := range citeRe.FindAllStringSubmatch(ans, -1) {
		if n, err := strconv.Atoi(m[1]); err == nil {
			cited[n] = true
		}
	}
	used := src[:0:0]
	for _, x := range src {
		if cited[x.N] {
			used = append(used, x)
		}
	}
	uncited := len(used) == 0
	if uncited {
		used = src
	}
	kept := 0
	if in.Choice == "cleaned" {
		kept = pp.Removed
	}
	if !s.recordGrounded(se, pp, out, ans, used, uncited, kept) {
		s.log.Error("late_response_dropped")
		s.fail(w, apiError{http.StatusGone, "ended"}, nil)
		return
	}
	writeJSON(w, http.StatusOK, s.stateOf(se))
}

// record appends a searchless exchange unless the session ended while the model was thinking.
func (s *Server) record(se *Session, q, ans string) bool {
	if _, err := s.store.Get(se.ID); err != nil {
		return false
	}
	se.mu.Lock()
	defer se.mu.Unlock()
	se.Messages = append(se.Messages, Msg{Role: "user", Text: q, Mode: "searchless"}, Msg{Role: "assistant", Text: ans, Mode: "searchless"})
	se.Questions++
	return true
}

func (s *Server) recordGrounded(se *Session, p Pending, sent, ans string, src []Source, uncited bool, kept int) bool {
	if _, err := s.store.Get(se.ID); err != nil {
		return false
	}
	se.mu.Lock()
	defer se.mu.Unlock()
	if se.Pending == nil || se.Pending.ID != p.ID {
		return false
	}
	se.Messages = append(se.Messages,
		Msg{Role: "user", Text: p.Original, Mode: "grounded", Sent: sent},
		Msg{Role: "assistant", Text: ans, Mode: "grounded", Sources: src, Uncited: uncited, Sent: sent})
	se.Questions++
	se.KeptOut += kept
	se.Pending = nil
	return true
}

func (s *Server) searchLabel() string {
	if s.search == nil {
		return ""
	}
	return s.search.Name()
}
