-- Instagram, read by our own engine (session cookie of the dummy account, GraphQL).
-- Times are INTEGER Unix seconds, UTC. Never a URL, a header, a body or the cookie.

-- One row per request sent to Instagram. ig-probe reports the last 24 hours from here.
CREATE TABLE IF NOT EXISTS ig_request_log (
	id          INTEGER PRIMARY KEY,
	endpoint    TEXT    NOT NULL,
	status      INTEGER,
	outcome     TEXT    NOT NULL,
	detail      TEXT,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at  INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_ig_request_log_created_at ON ig_request_log (created_at);

-- One row per run a person starts. One worker runs queued runs one at a time, oldest first.
-- status: queued, running, succeeded, stopped, failed.
CREATE TABLE IF NOT EXISTS ig_run (
	id                INTEGER PRIMARY KEY,
	hashtag           TEXT    NOT NULL,
	status            TEXT    NOT NULL,
	stop_reason       TEXT,
	error_message     TEXT,
	step              TEXT,
	owners_done       INTEGER NOT NULL DEFAULT 0,
	owners_total      INTEGER NOT NULL DEFAULT 0,
	owners_skipped    INTEGER NOT NULL DEFAULT 0,
	reels_found       INTEGER NOT NULL DEFAULT 0,
	reels_read        INTEGER NOT NULL DEFAULT 0,
	search_pages      INTEGER NOT NULL DEFAULT 0,
	requests_sent     INTEGER NOT NULL DEFAULT 0,
	current_owner     TEXT,
	page              INTEGER NOT NULL DEFAULT 0,
	unlimited         INTEGER NOT NULL DEFAULT 0 CHECK (unlimited IN (0, 1)),
	stop_requested_at INTEGER,
	created_at        INTEGER NOT NULL,
	started_at        INTEGER,
	searched_at       INTEGER,
	progress_at       INTEGER,
	finished_at       INTEGER
);

CREATE INDEX IF NOT EXISTS idx_ig_run_status_created_at ON ig_run (status, created_at);
CREATE INDEX IF NOT EXISTS idx_ig_run_hashtag_created_at ON ig_run (hashtag, created_at);

-- What one run read of one Reel. Append-only: the total of a hashtag at time T is the sum,
-- over every code, of its latest counted snapshot at or before T.
-- play_count is NULL when not read, never 0 in its place.
-- status: counted, views_hidden, private, not_found, limit_reached, blocked, unreachable, cancelled.
-- source: search (found by this run's search) or refresh (known, seen again on a crawled page).
CREATE TABLE IF NOT EXISTS ig_reel_snapshot (
	id             INTEGER PRIMARY KEY,
	run_id         INTEGER NOT NULL REFERENCES ig_run (id),
	hashtag        TEXT    NOT NULL,
	code           TEXT    NOT NULL,
	pk             TEXT    NOT NULL,
	owner_id       TEXT    NOT NULL,
	owner_username TEXT    NOT NULL,
	caption        TEXT    NOT NULL,
	taken_at       INTEGER NOT NULL,
	play_count     INTEGER,
	status         TEXT    NOT NULL,
	source         TEXT    NOT NULL,
	created_at     INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_ig_reel_snapshot_hashtag_code_created_at ON ig_reel_snapshot (hashtag, code, created_at);
CREATE INDEX IF NOT EXISTS idx_ig_reel_snapshot_run_id ON ig_reel_snapshot (run_id);
