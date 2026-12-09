# People's AI station

A walk-up AI kiosk for a library: one question, one answer, and a clear account
of what leaves the building.

This is the public copy of the station built for rootedloosely. It is a small Go
service that keeps one patron's session in memory, talks to an
OpenAI-compatible model endpoint (Ollama or llama.cpp server) and, optionally, a
search backend (the Brave Search API or a self-hosted SearXNG), and serves a
browser front end compiled to `web/`.

## What it does

- **Searchless.** The model answers alone. The page says the question never
  leaves the station's own equipment, and that the answer has no live sources
  and may be outdated or wrong.
- **Grounded search.** Needs a search backend (see Run). The question is held as
  *pending*; the patron sees the exact search that would leave, a cleaned
  version, and chooses **send as written**, **send cleaned** or **edit it
  myself**. The server sends exactly the text the patron saw (a mismatch is
  refused with 409 and nothing is sent). A dead search is an error, never a
  silent uncited answer. Answers cite sources by number; if the model cites
  none, all retrieved pages are listed and the page says so.
- **Cleaning is not a promise.** Pattern rules (email, phone, street address,
  card, account, SSN, IBAN, money amounts, ZIP), then a rewrite by the local
  model taught with worked examples, then the rules again on the model's
  output. The rules alone miss names, health details and places without a
  street suffix. The page always shows the outgoing text and says cleaning is
  imperfect; the "details kept out" counter counts pattern redactions only.
- **What we hold on you.** `GET /api/held` reads the live session, and the page
  shows it beside the same question on Google (signed out and signed in) and
  ChatGPT free.
- **Session safety.** An always-visible End session button wipes the server
  session and every piece of client state. Idle timeout (default 5 min) shows a
  quiet notice, a banner, then a full-screen countdown; real activity restarts
  the idle clock. The absolute cap (default 30 min) is enforced by the server on
  every request and by a one-second sweep.
- **English and Spanish** from the first screen.

## Data kept

Session state (conversation, pending search, counts) is in memory only and
dropped on End, timeout, cap or exit. The only thing written to disk is
`STATION_COUNTERS`: four whole numbers (`sessions`, `total_seconds`,
`questions`, `details_kept_out`). Logs are structured JSON with event names and
numbers only: no query text, no IP address, no user agent.

## Run

```sh
STATION_MODEL=qwen3.5:9b \
STATION_SEARCH=brave STATION_BRAVE_KEY="<your Brave Search API key>" \   # optional
STATION_COUNTERS=./counters.json \
go run .                                 # listens on 127.0.0.1:8088
```

Search backends (`STATION_SEARCH`):

- `brave`: the Brave Search API, its own independent index. Needs
  `STATION_BRAVE_KEY`. Brave sees the server's address and the approved query,
  never the patron; it keeps query records up to 90 days for billing.
- `searxng`: a self-hosted SearXNG at `STATION_SEARX_URL` (the `json` format
  enabled). Free, but upstream engines block small instances quickly.
- `perplexity`: the Perplexity Search API (`/search`, raw results; never the
  Sonar models). Needs `STATION_PERPLEXITY_KEY`.
- unset: searchless only.

Environment: `STATION_ADDR`, `STATION_LLM_URL` (default
`http://127.0.0.1:11434/v1`), `STATION_MODEL` (required), `STATION_SEARCH`,
`STATION_BRAVE_KEY`, `STATION_PERPLEXITY_KEY`, `STATION_SEARX_URL`,
`STATION_IDLE`, `STATION_CAP`, `STATION_COUNTERS`, `STATION_SECURE=1` behind
https. `STATION_TEST_CLOCK=1` lets `/?clock=fake` drive the countdown for the
browser tests; never set it on a station patrons use. The server binds to
loopback; put a tunnel in front for a thin client. Do not expose it publicly.

## Build and test

```sh
./build.sh            # src/*.ts -> web/*.js (both committed)
./build.sh --check    # fails when the compiled JavaScript is stale
go test ./...         # server tests (no browser)
go build -o /tmp/station .
```

The browser click tests live in the main repository, not here: they drive real
Safari through an internal toolkit. Plain `go test ./...` runs the server tests
and the answer-formatting tests (`e2e/md_test.mjs`, run with Node).

Theme: the site's aether palette, dark only. `web/piggy/tokens.css` is a byte copy of
the site's generated sheet; `web/station.css` sets `--bg: #12100C` on `:root`.

## Licence

GNU Affero General Public License v3.0. See [LICENSE](LICENSE).

The name "rootedloosely" is governed by its trademark policy; the licence above
covers the code.
