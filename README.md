# Hashtag Views Tracker

Full-stack application (**Go 1.27, SQLite, and a CLI** with a **React, TypeScript, Vite, and Tailwind CSS dashboard**) for tracking hashtag video views across **TikTok**, **Instagram**, and **Facebook**.

---

## How It Works

### TikTok
* **Direct Challenge Fetch:** Queries TikTok's challenge detail endpoint server-side to read unrounded `statsV2.videoCount` and `statsV2.viewCount`.
* **SQLite Cache & Upstream Pacing:** Stores cumulative snapshots in SQLite with a `5`-minute cache TTL (supports force refresh via **Perbarui**), `1.2s` minimum spacing between consecutive upstream requests, and automatic cooldown handling if TikTok returns HTTP `429` (`Retry-After`).

### Instagram

The built-in Instagram engine finds public Reels in Instagram's Top search results, matches the exact hashtag in each caption, and reads `play_count` from the author's Reels tab. Up to 3 runs go side by side; the rest wait in the queue and start, oldest first, as a slot frees. At most 20 runs can be queued or running at once, and at most 10 runs can be started per minute (both answer `429`). Each run has its own `IG_CONCURRENCY` workers, so up to 3 × `IG_CONCURRENCY` requests can be in flight on the dummy account (15 at the maximum of 5). When one run is blocked (expired session, rate limited, checkpoint, or an unrecognized answer), no run that was going sends another request, and the other running runs and every queued run are stopped with the same reason, so the dummy account is not hit again; start them again once the account is fine. The dashboard shows the queue, progress, stop reasons, and per-hashtag history.

The estimate adds the most recent readable play count for each unique Reel found across runs. A Reel with an unreadable count keeps its last readable value if one exists. Reels that have never had a readable count are listed separately. A stopped run shows the views gathered so far as a partial result.

Instagram runs and Reel snapshots live in the `ig_*` tables created by migration `003`. The dashboard and exports read those tables for Instagram. Older Apify Instagram rows remain available as archived data in the original tables.

### Facebook

* Reads indexed public videos and Reels via `apify/facebook-hashtag-scraper`, with optional enrichment via `apify/facebook-reels-scraper`.
* **Deduplication & Growth Deltas:** Deduplicates `(platform, video_id, hashtag)` in SQLite and computes run-over-run delta metrics without double-counting repeat videos.
* **Local Simulation Mode:** Includes a deterministic `mock` provider when `ALLOW_MOCK_MODE=true` for offline testing and demos without Apify credits.

---

## Environment Configuration & Feature Flags

Copy the example configuration file at the repository root:

```bash
cp .env.example .env
```

### Variables
| Variable | Default | Description |
| :--- | :--- | :--- |
| `ENABLED_PLATFORMS` | `instagram,facebook,tiktok` | Comma-separated enabled platforms (`ig`/`instagram`, `fb`/`facebook`, `tt`/`tiktok`). Disabled platforms return `403` from the API and are hidden in the UI. |
| `ALLOW_MOCK_MODE` | `true` | Allows local Facebook simulation runs. |
| `APIFY_API_TOKEN` | _(empty)_ | Apify API token for live Facebook scraping. |
| `HOST` | `127.0.0.1` | HTTP server bind host for `serve`. Defaults to loopback so reverse proxies or Cloudflare Tunnel handle external traffic; set `0.0.0.0` only when direct LAN/container access is required. |
| `PORT` | `8080` | HTTP server port for `serve`. |
| `DB_PATH` | `./data/hashtag-views.db` | SQLite database file path. |
| `FRONTEND_ORIGIN` | `http://localhost:5173` | Allowed CORS origin during separate frontend development. |
| `APIFY_FB_HASHTAG_ACTOR` | `apify/facebook-hashtag-scraper` | Override for the Facebook hashtag scraper actor ID. |
| `APIFY_FB_REELS_ACTOR` | `apify/facebook-reels-scraper` | Override for the optional Facebook Reels views enricher actor ID. |
| `IG_SESSION_COOKIE` | _(empty)_ | The whole Cookie header of the dedicated Instagram dummy account (never a personal one), copied from a browser signed in as it. Must carry `sessionid`, `csrftoken`, and `ds_user_id`. Store it in the gitignored `.env` and never paste it into a chat, an issue, or a file in the repo. When Instagram sends a newer cookie, the app keeps it in `instagram-session` next to `DB_PATH` and uses it until you paste a different one here. Required: the app does not sign in by itself, so when the session expires runs stop as `login_required` until you paste a fresh cookie and restart the server. |
| `IG_CONCURRENCY` | `pacing.concurrency` in `config/instagram.json` (`3`) | Optional override, `1` to `5`: how many owners' Reels tabs each run reads at once (each run has its own; 3 runs at once send up to 3 × this). Set `1` if Instagram starts answering `429` or asks for a checkpoint. |

Within a run, Instagram reads the search pages one after another, then reads owners' Reels tabs with `pacing.concurrency` (3) workers at once, with no pause between requests. Up to 3 runs go at once, each with its own workers. It stops when it detects a block, and a block stops every other run too. A server or network error is retried once after `retry_after_seconds` (30). A run has no page, owner, or request cap. It stops searching after `stop_search_after_empty_pages` (10) search pages in a row with no new Reel, and stops an owner's Reels tab after `stop_profile_after_empty_pages` (25) pages in a row without one of its Reels; those Reels are stored as `limit_reached`. Restart the server after editing `config/instagram.json`.

### Local Development vs. Production

* **Local Development (all platforms + Facebook simulation enabled):**
  ```bash
  ENABLED_PLATFORMS=instagram,facebook,tiktok ALLOW_MOCK_MODE=true ./bin/meta-views serve --port 8080
  ```
* **Production (TikTok-only, simulation disabled, platform switcher hidden):**
  ```bash
  ENABLED_PLATFORMS=tiktok ALLOW_MOCK_MODE=false DB_PATH=/var/data/hashtag-views.db ./bin/meta-views serve --port 8080
  ```

---

## Quick Start

### 1. Run Backend & Frontend Verification
```bash
make vet
make test
```

The Go test suite uses the race detector, which requires CGO and a compatible C compiler. On Windows with MSYS2 UCRT64 installed, add its `bin` directory to `PATH` and set `CGO_ENABLED=1` before running `make test`.

If GNU Make picks up WSL's Bash in PowerShell, run `make 'SHELL=C:/Windows/System32/cmd.exe' '.SHELLFLAGS=/c' test`.

The Instagram fixture test runs the HTTP API, queue, engine, and SQLite storage without an Instagram session.

```bash
cd backend
go test -count=1 -v ./internal/api -run '^TestIGARunIsQueuedThenReadWithItsTotal$'
```

### 2. Run in Development Mode (`:8080` API + `:5173` Vite UI)
```bash
make dev
```
Or start each process separately:
```bash
make dev-backend
make dev-frontend
```

### 3. Build and Serve the Dashboard (`:8080`)
```bash
make build
./bin/meta-views serve --port 8080
```

The Go server serves the dashboard from `frontend/dist`.

---

## CLI Usage

```bash
# Run local mock collection for Facebook
make fetch HASHTAG=gta LIMIT=30 MOCK=1

# Run live Facebook collection (requires APIFY_API_TOKEN)
make fetch HASHTAG=gta LIMIT=50

# Enrich Facebook videos with hidden feed view counts
make fetch HASHTAG=gta LIMIT=50 ENRICH_FB=1
```

To download a hashtag's videos as CSV (Excel UTF-8 BOM) or JSON, use the CSV and JSON buttons in the dashboard, or `GET /api/hashtags/{tag}/export?format=csv&platform=instagram` (`platform` is `instagram`, `facebook`, or `tiktok`).

To start an Instagram run, select **Instagram** in the dashboard or send `POST /api/instagram/runs` with a JSON body such as `{"hashtag":"gta"}`. The response contains the run ID. Read the run at `GET /api/instagram/runs/{id}` and its hashtag history at `GET /api/instagram/hashtags/{tag}/history`.

To check the local Instagram configuration without sending a request, run `make ig-probe-check tag=gta`. Use `make ig-probe tag=gta` for a live Instagram scan.

---

## Data Transparency

1. The app reports video play and view counts. Instagram totals are estimates based on the Reels found in search.
2. **Hidden Counts Separated:** Facebook videos that omit public view counts are not estimated; they are tracked separately under `videosMissingViews` and can optionally be enriched via `apify/facebook-reels-scraper`.
3. **Excel-Safe Exports:** CSV exports prepend a UTF-8 BOM (`\xEF\xBB\xBF`) and neutralize leading spreadsheet formula characters (`=`, `+`, `-`, `@`, `\t`, `\r`).
