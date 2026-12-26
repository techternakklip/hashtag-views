package service_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

func TestTwoRunsFinishedInTheSameSecondKeepTheirOwnTotals(t *testing.T) {
	db := openMigrated(t)
	first := seedRun(t, db, tag, igdomain.RunSucceeded, at(1, 10), counted("A", 100))
	second := seedRun(t, db, tag, igdomain.RunSucceeded, at(1, 10), counted("A", 150), counted("B", 50))

	totals := map[int64]any{}
	gains := map[int64]any{}
	for _, h := range history(t, db).Runs {
		totals[h.Run.ID], gains[h.Run.ID] = value(h.TotalAfter), value(h.Gain)
	}
	if totals[first] != int64(100) || totals[second] != int64(200) || gains[second] != int64(100) {
		t.Errorf("totals = %v, gains = %v; want 100 after the first run, 200 (+100) after the second", totals, gains)
	}

	d, err := service.GetIGRun(context.Background(), db, first)
	if err != nil {
		t.Fatal(err)
	}
	if d.Total == nil || d.Total.TotalViews != 100 || d.Total.Counted != 1 {
		t.Errorf("first run's total = %+v, want 100 from its one Reel, nothing from the second run", d.Total)
	}
}

func TestARunWhoseResultCannotBeStoredEndsAsFailedAndFreesItsHashtag(t *testing.T) {
	sqlDB, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ig.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	if _, err := sqlDB.Exec(`CREATE TRIGGER no_snapshots BEFORE INSERT ON ig_reel_snapshot BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, repo: store.NewRepository(sqlDB)}
	w.runner = service.NewIGRunner(w.repo, func() service.IGRunProvider { return w.p }, limits)
	w.instagram(searchPage(t, searchItem{"DgL9b2vtei6", 4038591685913340090, prince}), fixture(t, "profile_clips_page1.json"))
	id := w.start(tag)

	w.runNext()

	d := w.detail(id)
	if d.Run.Status != igdomain.RunFailed || d.Run.ErrorMessage == "" || d.Run.FinishedAt == 0 {
		t.Errorf("run = %+v, want failed with a message, not left running", d.Run)
	}
	if _, err := service.StartIGRun(context.Background(), w.repo, tag, time.Now()); err != nil {
		t.Errorf("starting the hashtag again: %v, want it free", err)
	}
}
