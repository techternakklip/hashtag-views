DELETE FROM ig_reel_snapshot
WHERE id NOT IN (SELECT MAX(id) FROM ig_reel_snapshot GROUP BY run_id, code);

DROP INDEX IF EXISTS idx_ig_reel_snapshot_run_id;
CREATE UNIQUE INDEX IF NOT EXISTS idx_ig_reel_snapshot_run_code ON ig_reel_snapshot (run_id, code);

UPDATE ig_run
SET status = 'failed',
	error_message = 'Run lain untuk hashtag ini sudah berjalan.',
	finished_at = CAST(strftime('%s', 'now') AS INTEGER)
WHERE status IN ('queued', 'running')
	AND id NOT IN (
		SELECT MIN(id) FROM ig_run WHERE status IN ('queued', 'running') GROUP BY hashtag
	);
CREATE UNIQUE INDEX IF NOT EXISTS idx_ig_run_one_open_per_hashtag ON ig_run (hashtag)
	WHERE status IN ('queued', 'running');

CREATE INDEX IF NOT EXISTS idx_ig_run_created_at_id ON ig_run (created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_ig_run_hashtag_finished ON ig_run (hashtag, finished_at DESC, id DESC)
	WHERE status IN ('succeeded', 'stopped');
