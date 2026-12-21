CREATE TABLE IF NOT EXISTS fb_request_log (
	id          INTEGER PRIMARY KEY,
	endpoint    TEXT    NOT NULL,
	status      INTEGER,
	outcome     TEXT    NOT NULL,
	detail      TEXT,
	meta_error  INTEGER,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	created_at  INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_fb_request_log_created_at ON fb_request_log (created_at);

CREATE TABLE IF NOT EXISTS fb_run (
	id                INTEGER PRIMARY KEY,
	hashtag           TEXT    NOT NULL,
	status            TEXT    NOT NULL,
	stop_reason       TEXT,
	error_message     TEXT,
	step              TEXT,
	owners_done       INTEGER NOT NULL DEFAULT 0,
	owners_total      INTEGER NOT NULL DEFAULT 0,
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

CREATE INDEX IF NOT EXISTS idx_fb_run_status_created_at ON fb_run (status, created_at);
CREATE INDEX IF NOT EXISTS idx_fb_run_hashtag_created_at ON fb_run (hashtag, created_at);

CREATE TABLE IF NOT EXISTS fb_reel_snapshot (
	id               INTEGER PRIMARY KEY,
	run_id           INTEGER NOT NULL REFERENCES fb_run (id),
	hashtag          TEXT    NOT NULL,
	video_id         TEXT    NOT NULL,
	post_id          TEXT    NOT NULL DEFAULT '',
	owner_id         TEXT    NOT NULL,
	owner_name       TEXT    NOT NULL,
	caption          TEXT    NOT NULL,
	posted_at        INTEGER NOT NULL,
	permalink        TEXT    NOT NULL DEFAULT '',
	play_count       INTEGER,
	play_count_label TEXT,
	status           TEXT    NOT NULL,
	source           TEXT    NOT NULL,
	created_at       INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_fb_reel_snapshot_hashtag_video_created_at ON fb_reel_snapshot (hashtag, video_id, created_at);
CREATE INDEX IF NOT EXISTS idx_fb_reel_snapshot_run_id ON fb_reel_snapshot (run_id);
