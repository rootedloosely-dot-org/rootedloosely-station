package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"sync"
	"time"
)

// Searcher is a grounded-search backend. Every backend is called by this server only: the patron's
// address, cookies and browser never reach it, only the query text the patron approved.
type Searcher interface {
	Search(ctx context.Context, query string, max int) ([]Hit, error)
	Ping(ctx context.Context) error
	Name() string
}

func (s *Searx) Name() string { return "searxng" }

// searchFromEnv picks the backend. STATION_SEARCH is "searxng" (needs STATION_SEARX_URL), "brave"
// (needs STATION_BRAVE_KEY), "perplexity" (needs STATION_PERPLEXITY_KEY) or empty for searchless only. A set STATION_SEARX_URL alone still means
// searxng, so existing setups keep working.
func searchFromEnv() (Searcher, error) {
	kind := os.Getenv("STATION_SEARCH")
	if kind == "" && os.Getenv("STATION_SEARX_URL") != "" {
		kind = "searxng"
	}
	switch kind {
	case "":
		return nil, nil
	case "searxng":
		u := os.Getenv("STATION_SEARX_URL")
		if u == "" {
			return nil, errors.New("STATION_SEARCH=searxng needs STATION_SEARX_URL")
		}
		return &Searx{Base: u, HTTP: httpClient()}, nil
	case "perplexity":
		key := os.Getenv("STATION_PERPLEXITY_KEY")
		if key == "" {
			return nil, errors.New("STATION_SEARCH=perplexity needs STATION_PERPLEXITY_KEY")
		}
		return &Perplexity{Base: perplexityBase, Key: key, HTTP: httpClient()}, nil
	case "brave":
		key := os.Getenv("STATION_BRAVE_KEY")
		if key == "" {
			return nil, errors.New("STATION_SEARCH=brave needs STATION_BRAVE_KEY")
		}
		return &Brave{Base: braveBase, Key: key, HTTP: httpClient()}, nil
	default:
		return nil, fmt.Errorf("STATION_SEARCH=%q: want searxng, brave or perplexity", kind)
	}
}

func searchName(s Searcher) string {
	if s == nil {
		return "none"
	}
	return s.Name()
}

const braveBase = "https://api.search.brave.com/res/v1/web/search"

// Brave is the Brave Search API: its own independent index. Brave sees this server's address and
// the approved query text; per its API privacy policy it keeps query records up to 90 days for billing.
type Brave struct {
	Base string
	Key  string
	HTTP *http.Client

	pingMu  sync.Mutex
	pingAt  time.Time
	pingErr error
	now     func() time.Time
}

// pingTTL bounds what /health can spend: at most one paid probe per window, however often it is called.
const pingTTL = 5 * time.Minute

func (b *Brave) Name() string { return "brave" }

func (b *Brave) Search(ctx context.Context, query string, max int) ([]Hit, error) {
	u, err := url.Parse(b.Base)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("count", strconv.Itoa(max))
	q.Set("safesearch", "strict")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Subscription-Token", b.Key)
	resp, err := b.HTTP.Do(req)
	if err != nil {
		// A *url.Error's text carries the request URL, and the URL carries the patron's query.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("brave search: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("brave search read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("brave search status %d", resp.StatusCode)
	}
	var out struct {
		Web struct {
			Results []struct {
				Title       string `json:"title"`
				URL         string `json:"url"`
				Description string `json:"description"`
			} `json:"results"`
		} `json:"web"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("brave search reply is not Brave JSON: %w", err)
	}
	var hits []Hit
	for _, r := range out.Web.Results {
		if !citable(r.URL) {
			continue
		}
		hits = append(hits, Hit{Title: r.Title, URL: r.URL, Content: r.Description})
		if len(hits) == max {
			break
		}
	}
	return hits, nil
}

// Ping spends one real query, so a key that is wrong or out of credit shows as down, not as fine.
// The result is reused for pingTTL so repeated health checks cannot run up the bill.
func (b *Brave) Ping(ctx context.Context) error {
	b.pingMu.Lock()
	defer b.pingMu.Unlock()
	now := time.Now
	if b.now != nil {
		now = b.now
	}
	if !b.pingAt.IsZero() && now().Sub(b.pingAt) < pingTTL {
		return b.pingErr
	}
	// The probe runs on its own deadline, so a caller that hangs up cannot cache a false "down".
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, err := b.Search(pctx, "library", 1)
	b.pingAt, b.pingErr = now(), err
	return err
}

const perplexityBase = "https://api.perplexity.ai/search"

// Perplexity is the Perplexity Search API (raw ranked results from its own index; not the Sonar
// chat models, which are banned here). Its Search terms let Perplexity keep and use search data
// for its own products, and zero retention does not cover search: see docs/library/search-options.md.
type Perplexity struct {
	Base string
	Key  string
	HTTP *http.Client

	pingMu  sync.Mutex
	pingAt  time.Time
	pingErr error
}

func (p *Perplexity) Name() string { return "perplexity" }

func (p *Perplexity) Search(ctx context.Context, query string, max int) ([]Hit, error) {
	body, err := json.Marshal(map[string]any{"query": query, "max_results": max})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.Base, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+p.Key)
	resp, err := p.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("perplexity search: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("perplexity search read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("perplexity search status %d", resp.StatusCode)
	}
	var out struct {
		Results []struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Snippet string `json:"snippet"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("perplexity search reply is not Search API JSON: %w", err)
	}
	var hits []Hit
	for _, r := range out.Results {
		if !citable(r.URL) {
			continue
		}
		hits = append(hits, Hit{Title: r.Title, URL: r.URL, Content: r.Snippet})
		if len(hits) == max {
			break
		}
	}
	return hits, nil
}

// Ping: one real request at most every pingTTL, on its own deadline (same rules as Brave).
func (p *Perplexity) Ping(ctx context.Context) error {
	p.pingMu.Lock()
	defer p.pingMu.Unlock()
	if !p.pingAt.IsZero() && time.Since(p.pingAt) < pingTTL {
		return p.pingErr
	}
	pctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, err := p.Search(pctx, "library", 1)
	p.pingAt, p.pingErr = time.Now(), err
	return err
}
