package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBraveSendsOnlyTheApprovedQueryWithTheKey(t *testing.T) {
	var gotQ, gotKey, gotCookie, gotSafe string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQ, gotKey, gotCookie, gotSafe = r.URL.Query().Get("q"), r.Header.Get("X-Subscription-Token"), r.Header.Get("Cookie"), r.URL.Query().Get("safesearch")
		io.WriteString(w, `{"web":{"results":[{"title":"One","url":"https://one.example/","description":"a"},{"title":"No URL","url":""},{"title":"Two","url":"https://two.example/","description":"b"},{"title":"Three","url":"https://three.example/"}]}}`)
	}))
	defer srv.Close()
	b := &Brave{Base: srv.URL, Key: "k-test", HTTP: srv.Client()}
	hits, err := b.Search(context.Background(), "library hours", 2)
	if err != nil {
		t.Fatal(err)
	}
	if gotQ != "library hours" || gotKey != "k-test" || gotCookie != "" || gotSafe != "strict" {
		t.Fatalf("request: q=%q key=%q cookie=%q safesearch=%q", gotQ, gotKey, gotCookie, gotSafe)
	}
	if len(hits) != 2 || hits[0].URL != "https://one.example/" || hits[1].Content != "b" {
		t.Fatalf("hits: %+v", hits)
	}
}

func TestBraveFailuresNeverCarryTheQuery(t *testing.T) {
	b := &Brave{Base: "http://127.0.0.1:1/res", Key: "k", HTTP: http.DefaultClient}
	_, err := b.Search(context.Background(), "needle-brave-dead", 3)
	if err == nil || strings.Contains(err.Error(), "needle-brave-dead") {
		t.Fatalf("dead endpoint error leaks or is missing: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	b = &Brave{Base: srv.URL, Key: "bad", HTTP: srv.Client()}
	if err := b.Ping(context.Background()); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("a refused key must make Ping fail loudly: %v", err)
	}
}

func TestSearchFromEnv(t *testing.T) {
	cases := []struct {
		kind, searx, brave, want string
		bad                      bool
	}{
		{"", "", "", "none", false},
		{"", "http://sx", "", "searxng", false},
		{"brave", "", "k", "brave", false},
		{"brave", "", "", "", true},
		{"searxng", "", "", "", true},
		{"google", "", "", "", true},
		{"perplexity", "", "", "", true},
	}
	for _, c := range cases {
		t.Setenv("STATION_SEARCH", c.kind)
		t.Setenv("STATION_SEARX_URL", c.searx)
		t.Setenv("STATION_BRAVE_KEY", c.brave)
		s, err := searchFromEnv()
		if c.bad {
			if err == nil {
				t.Fatalf("%+v: want a config error", c)
			}
			continue
		}
		if err != nil || searchName(s) != c.want {
			t.Fatalf("%+v: got %s, %v", c, searchName(s), err)
		}
	}
}

func TestBravePingSpendsAtMostOneQueryPerWindow(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		io.WriteString(w, `{"web":{"results":[]}}`)
	}))
	defer srv.Close()
	at := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	b := &Brave{Base: srv.URL, Key: "k", HTTP: srv.Client(), now: func() time.Time { return at }}
	for i := 0; i < 50; i++ {
		if err := b.Ping(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatalf("50 health checks spent %d paid queries, want 1", calls)
	}
	at = at.Add(pingTTL)
	_ = b.Ping(context.Background())
	if calls != 2 {
		t.Fatalf("after the window the probe must run again: %d calls", calls)
	}
}

func TestBravePingIgnoresACallerThatHangsUp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"web":{"results":[]}}`)
	}))
	defer srv.Close()
	b := &Brave{Base: srv.URL, Key: "k", HTTP: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := b.Ping(ctx); err != nil {
		t.Fatalf("a cancelled caller made the probe fail: %v", err)
	}
	if err := b.Ping(context.Background()); err != nil {
		t.Fatalf("a cancelled caller poisoned the cached health: %v", err)
	}
}

func TestPerplexitySendsQueryInBodyWithBearerKey(t *testing.T) {
	var gotBody map[string]any
	var gotAuth, gotURLQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotURLQuery = r.Header.Get("Authorization"), r.URL.RawQuery
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		io.WriteString(w, `{"id":"x","results":[{"title":"A","url":"https://a.example/","snippet":"s"},{"title":"none","url":""},{"title":"B","url":"https://b.example/"}]}`)
	}))
	defer srv.Close()
	p := &Perplexity{Base: srv.URL, Key: "pk", HTTP: srv.Client()}
	hits, err := p.Search(context.Background(), "needle-pplx", 2)
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer pk" || gotBody["query"] != "needle-pplx" || gotURLQuery != "" {
		t.Fatalf("auth=%q body=%v urlquery=%q", gotAuth, gotBody, gotURLQuery)
	}
	if len(hits) != 2 || hits[0].Content != "s" || hits[1].URL != "https://b.example/" {
		t.Fatalf("hits: %+v", hits)
	}
	dead := &Perplexity{Base: "http://127.0.0.1:1/search", Key: "k", HTTP: http.DefaultClient}
	if _, err := dead.Search(context.Background(), "needle-pplx-dead", 1); err == nil || strings.Contains(err.Error(), "needle-pplx-dead") {
		t.Fatalf("dead endpoint error leaks or is missing: %v", err)
	}
}

// Every backend drops results that cannot be a safe source link before counting toward max, so junk
// never takes a slot or reaches the page as an href.
func TestEveryBackendKeepsOnlyHTTPLinksWithAHost(t *testing.T) {
	bad := []string{"", "http:///go/v1/AcQVII0Ou1H4", "javascript:alert(1)", "data:text/html,x", "ftp://f.example/", "//no-scheme.example/", "https://"}
	good := []string{"https://one.example/", "http://two.example/p?q=1"}
	for _, u := range bad {
		if citable(u) {
			t.Errorf("citable(%q) = true, want false", u)
		}
	}
	for _, u := range good {
		if !citable(u) {
			t.Errorf("citable(%q) = false, want true", u)
		}
	}
	var items []map[string]string
	for _, u := range bad {
		items = append(items, map[string]string{"title": "bad", "url": u})
	}
	for _, u := range good {
		items = append(items, map[string]string{"title": "good", "url": u})
	}
	list, _ := json.Marshal(items)
	bodies := map[string]string{
		"searx":      `{"results":` + string(list) + `}`,
		"brave":      `{"web":{"results":` + string(list) + `}}`,
		"perplexity": `{"results":` + string(list) + `}`,
	}
	for name, body := range bodies {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
		var s Searcher
		switch name {
		case "searx":
			s = &Searx{Base: srv.URL, HTTP: srv.Client()}
		case "brave":
			s = &Brave{Base: srv.URL, Key: "k", HTTP: srv.Client()}
		case "perplexity":
			s = &Perplexity{Base: srv.URL, Key: "k", HTTP: srv.Client()}
		}
		hits, err := s.Search(context.Background(), "q", 2)
		srv.Close()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(hits) != 2 || hits[0].URL != good[0] || hits[1].URL != good[1] {
			t.Errorf("%s kept %+v, want only the two http(s) links with a host", name, hits)
		}
	}
}
