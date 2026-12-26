package service_test

import (
	"context"
	"testing"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

type snap struct {
	code   string
	status igdomain.ReelStatus
	source igdomain.SnapshotSource
}

func seedSnapshots(t *testing.T, db *store.Repository, finishedAt int64, snaps ...snap) int64 {
	t.Helper()
	ctx := context.Background()
	id, _, err := db.IGCreateRun(ctx, tag, finishedAt-60)
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]store.IGSnapshotRow, len(snaps))
	for i, s := range snaps {
		var views *int64
		if s.status == igdomain.ReelCounted {
			v := int64(100)
			views = &v
		}
		rows[i] = store.IGSnapshotRow{
			RunID: id, Hashtag: tag, Code: s.code, PK: uint64(i + 1), OwnerID: "1", OwnerUsername: "owner",
			Caption: "#" + tag, TakenAt: at(1, 0), PlayCount: views, Status: string(s.status), Source: string(s.source), CreatedAt: finishedAt,
		}
	}
	if err := db.IGInsertSnapshots(ctx, rows); err != nil {
		t.Fatal(err)
	}
	if err := db.IGFinishRun(ctx, id, store.IGRunEnd{Status: string(igdomain.RunSucceeded), FinishedAt: finishedAt}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestOnlyReelsWhoseViewsWereReadCountAsRefreshedAndOnlySearchFindsCount(t *testing.T) {
	db := openMigrated(t)
	seedSnapshots(t, db, at(1, 10),
		snap{"A", igdomain.ReelCounted, igdomain.SourceSearch},
		snap{"B", igdomain.ReelCounted, igdomain.SourceSearch},
		snap{"D", igdomain.ReelCounted, igdomain.SourceSearch})
	second := seedSnapshots(t, db, at(2, 10),
		snap{"A", igdomain.ReelBlocked, igdomain.SourceRefresh},
		snap{"B", igdomain.ReelCounted, igdomain.SourceRefresh},
		snap{"D", igdomain.ReelCancelled, igdomain.SourceSearch},
		snap{"C", igdomain.ReelCounted, igdomain.SourceSearch})

	h := history(t, db).Runs[0]
	if h.Run.ID != second || h.Found != 2 || h.New != 1 || h.Refreshed != 1 {
		t.Errorf("second run in history: found %d, new %d, refreshed %d; want 2 found by search (C, D), 1 new (C), 1 refreshed (B, not the blocked A or the cancelled D)", h.Found, h.New, h.Refreshed)
	}

	d, err := service.GetIGRun(context.Background(), db, second)
	if err != nil {
		t.Fatal(err)
	}
	if d.Gathered.New != 1 || d.Gathered.Refreshed != 1 {
		t.Errorf("second run gathered = %+v, want 1 new and 1 refreshed", d.Gathered)
	}
}
