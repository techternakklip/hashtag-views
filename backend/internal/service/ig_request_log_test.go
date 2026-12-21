package service_test

import (
	"context"
	"testing"
	"time"

	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

func TestTheRequestLogKeepsThirtyDays(t *testing.T) {
	repo := openMigrated(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	day := 24 * time.Hour
	for _, age := range []time.Duration{31 * day, 30*day + time.Minute, 29 * day, time.Hour} {
		entry := store.IGRequestLogEntry{Endpoint: "search", Outcome: "ok", CreatedAt: now.Add(-age).Unix()}
		if err := repo.IGInsertRequestLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.PruneIGRequestLog(ctx, repo, now); err != nil {
		t.Fatal(err)
	}
	left, err := repo.IGCountRequestsSince(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	if left != 2 {
		t.Fatalf("%d request rows left, want the 2 from the last 30 days", left)
	}
}
