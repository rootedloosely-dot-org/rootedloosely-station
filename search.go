package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Searx is an optional SearXNG endpoint. Search engines see this server, never the patron.
type Searx struct {
	Base string
	HTTP *http.Client
}

type Hit struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
}

// Search sends query exactly as given and returns up to max hits. query is the only patron-derived
// value in the request: the call carries no cookies and sets no user agent from the patron.
func (s *Searx) Search(ctx context.Context, query string, max int) ([]Hit, error) {
	u, err := url.Parse(strings.TrimRight(s.Base, "/") + "/search")
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("q", query)
	q.Set("format", "json")
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "library-station")
	resp, err := s.HTTP.Do(req)
	if err != nil {
		// A *url.Error's text carries the request URL, and the URL carries the patron's query.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return nil, fmt.Errorf("search endpoint: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("search endpoint read: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("search endpoint status %d", resp.StatusCode)
	}
	var out struct {
		Results []Hit `json:"results"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("search endpoint reply is not SearXNG JSON: %w", err)
	}
	var hits []Hit
	for _, h := range out.Results {
		if !citable(h.URL) {
			continue
		}
		hits = append(hits, h)
		if len(hits) == max {
			break
		}
	}
	return hits, nil
}

// citable reports whether a result URL may be shown as a source: http or https with a host. Engines
// do return junk (SearXNG's Brave engine hands back hostless "http:///go/v1/..." redirect paths), and
// the front end turns every source into a link, so a javascript: or data: URL here would run on tap.
func citable(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
}

// Ping checks the instance answers, so a dead search never silently turns into uncited answers.
func (s *Searx) Ping(ctx context.Context) error {
	_, err := s.Search(ctx, "health", 1)
	return err
}
