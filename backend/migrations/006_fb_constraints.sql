DELETE FROM fb_reel_snapshot
WHERE id NOT IN (SELECT MAX(id) FROM fb_reel_snapshot GROUP BY run_id, video_id);

DROP INDEX IF EXISTS idx_fb_reel_snapshot_run_id;
CREATE UNIQUE INDEX IF NOT EXISTS idx_fb_reel_snapshot_run_video ON fb_reel_snapshot (run_id, video_id);

UPDATE fb_run
SET status = 'failed',
	error_message = 'Run lain untuk hashtag ini sudah berjalan.',
	finished_at = CAST(strftime('%s', 'now') AS INTEGER)
WHERE status IN ('queued', 'running')
	AND id NOT IN (
		SELECT MIN(id) FROM fb_run WHERE status IN ('queued', 'running') GROUP BY hashtag
	);
CREATE UNIQUE INDEX IF NOT EXISTS idx_fb_run_one_open_per_hashtag ON fb_run (hashtag)
	WHERE status IN ('queued', 'running');

CREATE INDEX IF NOT EXISTS idx_fb_run_created_at_id ON fb_run (created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_fb_run_hashtag_finished ON fb_run (hashtag, finished_at DESC, id DESC)
	WHERE status IN ('succeeded', 'stopped');
