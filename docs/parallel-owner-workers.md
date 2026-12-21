# Plan: parallel workers for step 2 (owners' Reels tabs)

Status: steps 0 to 4 done (12 December 2026). Runs crawl up to
`concurrency` owners at once, and the run panel lists every owner being
crawled with its page.

An Instagram run has two steps. Step 1 pages through search and is quick.
Step 2 opens the Reels tab of every owner found in step 1, one request at a
time, and takes almost all of the run. This plan has step 2 crawl several
owners at once.

## Why

From `ig_request_log` and `ig_run` in the local database:

| Run | Step 1 (search) | Step 2 (owners) | Requests in step 2 |
|---|---|---|---|
| #8 `gta6` | 94 s | 1,939 s (~32 min) | ~2,030 for 573 owners |
| #11 `gta5` | 16 s | 1,021 s (~17 min) | ~1,000 for 82 owners |

- `profile_reels` averages about 1 s per request over 7,761 requests.
- There are no pauses (`no_pause` is on).
- Step 2 therefore takes about one second per request.
- Across all of these, the log has no 429 and no block.

With 3 workers, run #8's step 2 should drop to about 11 minutes.

## Decisions (maintainer, 12 December 2026)

1. **3 workers by default, set by env.** `IG_CONCURRENCY` overrides
   `pacing.concurrency` in `config/instagram.json`. Allowed range is 1 to 5;
   1 behaves exactly like today.
2. **No pauses, ever.**
   - The account has had no trouble at the current pace, so the pause
     settings and `IG_NO_PAUSE` are removed rather than kept as an unused
     switch.
   - Kept: the 30 s retry after a 5xx or network error (`retry_after_seconds`)
     and the 20 s timeout.
3. **The run panel shows every owner being crawled**, each with its page,
   while step 2 runs.

## The real bottleneck is the client, not the engine

`fetch()` in [web_provider.go](../backend/internal/instagram/web_provider.go)
holds `WebClient.mu` for the whole HTTP request, and for the 30 s retry sleep
too. Making only the engine parallel would change nothing: every worker would
queue on that mutex. Both the client and the engine have to change.

## Steps

Each step leaves `go test ./...` and `npm test` green and can be checked on
its own.

### Step 0: remove pauses (done)

| File | Change |
|---|---|
| `config/instagram.json` | Drop `no_pause`, `pause_min_seconds`, `pause_max_seconds`, `long_pause_every`, `long_pause_min_seconds`, `long_pause_max_seconds`. The loader refuses unknown fields, so the file and the loader change together |
| `backend/internal/config/instagram.go` | Drop those fields, the `IG_NO_PAUSE` override and their validation |
| `backend/internal/instagram/web_provider.go` | Drop `PauseMin/Max`, `LongPause*`, `NoPause`, `waitTurn`, `lastDoneAt`, `sinceLongPause`, `jitter`. Keep `sleep` for the retry |
| `backend/internal/cli/ig_probe.go`, `cli/instagram.go` | Drop the pause wording and the `no_pause` log field |
| Tests | Drop the pause tests (`TestNoPauseSkipsEveryWaitBetweenRequests`, the long-pause test, `TestAPauseShorterThanTheMinimumIsRefused`, `IG_NO_PAUSE` cases); keep the retry tests |
| `.env.example`, `README.md` | Drop `IG_NO_PAUSE` |

### Step 1: concurrency setting (done)

- `pacing.concurrency` in `config/instagram.json`, checked-in value `3`.
- `IG_CONCURRENCY` overrides it. Anything outside 1 to 5, or not a number, is
  refused at startup with a clear error, like `IG_MAX_REQUESTS_PER_DAY`.
- One value feeds two places:
  - `WebConfig.Concurrency`: how many requests may be in flight.
  - `engine.Limits.OwnerWorkers`: how many owners are crawled at once.
- `Limits.Unlimited()` keeps `OwnerWorkers`.
- The startup log and the `ig-probe` budget line print it.
- `.env.example` and `README.md` gain `IG_CONCURRENCY`.

### Step 2: make `WebClient` safe to use from several goroutines (done)

In [web_provider.go](../backend/internal/instagram/web_provider.go). With
concurrency 1 the behaviour must be identical to today.

**What runs at the same time:** `slots chan struct{}` of size
`cfg.Concurrency` on each `WebProvider`, which is one per run. (It was on the
one `WebClient` at first, so app-wide. The maintainer changed it on
2026-12-18 so that runs side by side do not run at half speed: two runs of 3
can now have 6 requests in flight.) A slot is held for one attempt only; the
30 s retry wait holds no slot and no lock.

**`WebClient.mu` guards only short sections, never the HTTP call:**
- Checking the caps and reserving the request: `p.sent++` and a client-wide
  `inFlight++`. The daily cap becomes `sentToday + inFlight >= cap`, so caps
  stay checked before a request is sent even with 3 callers. On a failed send
  `inFlight` goes back down; the request still counts toward `sent`, as today.
- Reading the cookie header for a request, and every change to `c.session`
  (`keepNewerCookies`, the login cookie merge).
- `onSessionChanged` (which writes `data/instagram-session`). It is called
  with the lock held; this is rare and short.

**Runs without the lock:** `c.send()`, reading the body, `classify` and
parse, `c.record()` (SQLite already queues writes: `SetMaxOpenConns(1)` and
`busy_timeout`).

**Per-run session state on `WebProvider`:**
- `tokens` and `signedIn` gain their own `sessionMu`, taken by
  `pageTokens()`, `SignIn()` and the sign-in path of `withSession()`.
- `tokensGen` counts token refreshes. A worker that hits `login_required`
  checks the generation under `sessionMu`. If another worker already signed in
  and refreshed the tokens, it retries with the new ones; otherwise it signs
  in itself.
- The "sign in at most once per run" rule holds with any number of workers.
- `RequestsSent()` reads `sent` under the lock, as today.

**Probe callbacks** (`every`, `unrecognized`, used by `ig-probe -keep`) run
under a small mutex of their own so files are not written at the same time.

### Step 3: worker pool in the engine (done)

As built:
- The next owner, private or public, is taken only when a worker is free. So
  with one worker the order of events and progress is exactly the old
  sequential one, and with three, up to three owners are crawled at once.
- A worker waits until its page has been reported (one SQLite write) before
  its next request, so the stored progress is never behind the requests
  sent.

In [engine/run.go](../backend/internal/engine/run.go). Step 1 (search) stays
sequential: each page needs the cursor of the one before. The engine still
imports only `instagram` and `igdomain`.

**Run in the main goroutine, before the workers start:**
- Skip private owners: status `private`, event, progress, as today.
- Take the public owners up to `MaxOwnersPerRun`, and remember whether there
  were more.

**Workers:**
- `OwnerWorkers` goroutines, 0 or 1 meaning one, read owners from a buffered,
  closed channel and call `lookupOwner`.
- Each worker sends its updates on one channel: page read (owner, page, Reels
  on page), owner done (refreshed Reels, Reels read), owner failed (error).

**The main goroutine is the only one that changes shared state:**
- `result.Refreshed`, `OwnersChecked`, `Progress`, events.
- So `report` and `event` are still called from one goroutine, and
  `IGUpdateRunProgress` never runs in parallel.

**Reel statuses need no lock.** Each owner's targets point at distinct
elements of `result.Reels`, so a worker writes only its own owner's Reels.
The main goroutine reads `result.Reels` only after every worker has finished.

**Stopping:**
- Workers run under `context.WithCancelCause(ctx)`.
- The first real error from any worker (block, 429, request cap, Instagram
  unreachable, or an error of our own) cancels the others with that error as
  the cause.
- Errors the other workers get because of that cancellation are ignored.
- After the workers finish, in this order:
  1. If the parent context was cancelled ("Hentikan run", server shutdown),
     its cause wins: `cancelled`.
  2. Otherwise the first worker error goes through `stop()` as today: a known
     stop reason marks the unchecked Reels; an error of our own is returned.
  3. Otherwise, if owners were left over the cap, `stop(ErrLimitReached)`.
- An owner cut off mid-crawl keeps the targets it already found; the rest are
  marked by `stop()` as today.

**Progress:**
- `Progress` gains `ActiveOwners []ActiveOwner{Owner string, Page int}`,
  maintained by the main goroutine: added on the first page, page updated on
  each page, removed when done or failed.
- `CurrentOwner` and `Page` stay, set from the latest page report, so the
  `ig_run` columns keep working without a migration.

**Order:** owners finish in any order, so `Refreshed` and the done events are
no longer in group order. Tests compare them as sets.

### Step 4: service, API, run panel (done)

**Service** ([service/ig_runner.go](../backend/internal/service/ig_runner.go)):
- The runner keeps the latest `ActiveOwners` of the running run in memory,
  next to `events`, and forgets them when the run ends.
- `IGRunner.ActiveOwners(id)` returns a copy.
- Nothing is stored in SQLite for this.

**API** ([api/instagram.go](../backend/internal/api/instagram.go)):
- `InstagramRuns` gains `ActiveOwners func(id int64) []service.IGActiveOwner`.
- `GET /api/instagram/runs/{id}` adds `activeOwners: [{owner, page}]` while
  the run is `running`, like `events`, and `[]` otherwise.

**Frontend:**

| File | Change |
|---|---|
| `src/types.ts` | `IGActiveOwner { owner: string; page: number }`, `activeOwners` on `IGRunDetail` |
| `src/components/instagram/InstagramRunPanel.tsx` | In step 2: "Langkah 2 dari 2: membuka tab Reels 3 akun sekaligus", then one line per owner, "@owner · halaman ke-N". With one active owner the line reads as today. With none: "pindah ke akun berikutnya…" |
| `src/App.instagram.test.tsx` | A running run with three active owners shows all three with their pages; one active owner reads as before |

## Rules that must not change

- A block (login wall, checkpoint, 429, unknown response) stops the whole
  run, every worker. What was read is kept, the rest is marked; never a total
  of 0.
- Per-run and daily caps are checked before a request is sent. They are never
  exceeded, whatever the number of workers.
- At most one sign-in per run.
- One Reels-tab crawl per owner per run, with every target of that owner;
  stop rules per owner unchanged, including the 25-empty-pages rule.
- A collab Reel is crawled once, from its owner.
- `play_count` null stays null.
- "Hentikan run" stops every worker at its next request.

## Tests

**Engine** (`FixtureProvider` is already guarded by a mutex):
- 3 workers give the same Reels, statuses and total as 1 worker.
- A block on one owner stops the run with that reason; Reels of owners not
  crawled are marked `blocked`.
- "Hentikan run" during step 2 ends as `cancelled` and keeps what was read.
- `MaxOwnersPerRun` is respected: no more owners crawled than the cap, and
  the run ends `limit_reached` when owners were left.
- Progress lists every active owner with its page, and none once all are
  done.

**`WebProvider`** (httptest):
- Never more requests in flight than `Concurrency`, counted in the handler.
- The per-run and daily caps are not exceeded with 3 goroutines racing for
  the last request.
- Two `login_required` answers at the same time lead to one sign-in.
- A worker waiting out the 30 s retry does not hold up the others.

**Config:**
- `IG_CONCURRENCY` overrides the file.
- `0`, `6` and `abc` are refused.
- The removed pause fields are refused as unknown fields.

All of it under `go test -race ./...`. The race detector needs CGO and a C
compiler on Windows; see README.

## How to try it

1. `make ig-probe-check tag=gta`: the budget line shows concurrency 3 and no
   pause.
2. A run on a small hashtag (`starwarsindo`): it succeeds, and the panel shows
   several owners at once.
3. A run on `gta6`, compared with run #8: the step 2 time is
   `finished_at - searched_at` in `ig_run`.
4. Check `ig_request_log` for `blocked` or a 429 after the run.

## Check against real Instagram (12 December 2026)

Not done yet:
- Run #15 (`starwarsindo`) stopped at its first request. Instagram redirected
  the page-token request to `/accounts/update_risky_contactpoint`: the dummy
  account is asked to confirm its contact details.
- No worker had started, and nothing had been sent since run #14 on
  11 December, so the cause is the account, not this change.
- The run stopped as designed: `unrecognized_response`, 1 request, no retry.
- Runs 3 and 4 of "How to try it" wait until a person has cleared that
  prompt in a normal browser signed in as the dummy account.

Offline, through the HTTP API, queue, runner, the engine with 3 workers and
SQLite (fixtures, race detector): passing.

## Risks and open points

- **Block risk.** Three requests at once from one account is about three times
  today's rate. Instagram's threshold is unknown. If 429s or checkpoints
  start, set `IG_CONCURRENCY=1` and restart the server; nothing else needs to
  change.
- **Long runs lose everything if the server stops.** Snapshots are written
  only at the end of a run: run #12 lost 73 minutes of reading. That is out
  of scope here; saving per owner would be a separate change.
- **Sign-in while workers wait.** During a sign-in, the other workers wait for
  `sessionMu`. That costs a few seconds once per run at most.
