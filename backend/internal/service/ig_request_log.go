package service

import (
	"context"
	"time"

	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/store"
)

type IGRequestLog struct {
	repo *store.Repository
}

func NewIGRequestLog(repo *store.Repository) *IGRequestLog {
	return &IGRequestLog{repo: repo}
}

func (l *IGRequestLog) CountSince(ctx context.Context, since time.Time) (int, error) {
	return l.repo.IGCountRequestsSince(ctx, since.Unix())
}

func (l *IGRequestLog) Record(ctx context.Context, r instagram.RequestRecord) error {
	return l.repo.IGInsertRequestLog(ctx, store.IGRequestLogEntry{
		Endpoint:   string(r.Endpoint),
		Status:     r.Status,
		Outcome:    string(r.Outcome),
		Detail:     r.Detail,
		DurationMS: r.Duration.Milliseconds(),
		CreatedAt:  r.At.Unix(),
	})
}
