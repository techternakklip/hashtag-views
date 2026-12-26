package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/store"
)

const igRecentRuns = 20

type IGRun struct {
	ID            int64
	Hashtag       string
	Status        igdomain.RunStatus
	StopReason    igdomain.StopReason
	ErrorMessage  string
	Step          string
	OwnersDone    int
	OwnersTotal   int
	OwnersSkipped int
	ReelsFound    int
	ReelsRead     int
	SearchPages   int
	RequestsSent  int
	QueuePosition int
	CurrentOwner  string
	Page          int
	StopRequested bool
	CreatedAt     int64
	StartedAt     int64
	SearchedAt    int64
	ProgressAt    int64
	FinishedAt    int64
}

type IGRunDetail struct {
	Run      IGRun
	Gathered IGRunGathered
	Total    *IGHashtagTotal
}

type IGRunGathered struct {
	Views     int64
	Counted   int
	New       int
	Refreshed int
	LeftOut   map[igdomain.ReelStatus]int
}

func NormalizeIGHashtag(tag string) (string, error) {
	tag = strings.TrimSpace(tag)
	if !igdomain.ValidHashtag(tag) {
		return "", newIGError(IGBadRequest, "Hashtag hanya boleh berisi huruf, angka dan _, paling panjang 100 karakter", nil)
	}
	return strings.ToLower(strings.TrimPrefix(tag, "#")), nil
}

func StartIGRun(ctx context.Context, repo *store.Repository, tag string, now time.Time) (int64, error) {
	hashtag, err := NormalizeIGHashtag(tag)
	if err != nil {
		return 0, err
	}
	id, created, err := repo.IGCreateRun(ctx, hashtag, now.Unix())
	if errors.Is(err, store.ErrIGQueueFull) {
		return 0, newIGError(IGTooMany, fmt.Sprintf("Antrean Instagram penuh (paling banyak %d run menunggu atau berjalan). Tunggu sampai ada yang selesai, lalu coba lagi.", store.IGMaxOpenRuns), err)
	}
	if err != nil {
		return 0, igInternal("start ig run", err)
	}
	if !created {
		return 0, newIGError(IGConflict, fmt.Sprintf("#%s sudah ada di antrean atau sedang berjalan.", hashtag), nil)
	}
	return id, nil
}

func StopIGRun(ctx context.Context, repo *store.Repository, id int64, now time.Time) (bool, error) {
	row, found, err := repo.IGGetRun(ctx, id)
	if err != nil {
		return false, igInternal("get ig run", err)
	}
	if !found {
		return false, newIGError(IGNotFound, "Run tidak ditemukan", nil)
	}
	if row.Status == string(igdomain.RunQueued) {
		stopped, err := repo.IGStopQueuedRun(ctx, id, string(igdomain.StopCancelled), now.Unix())
		if err != nil {
			return false, igInternal("stop queued ig run", err)
		}
		if stopped {
			return false, nil
		}
	}
	requested, err := repo.IGRequestStop(ctx, id, now.Unix())
	if err != nil {
		return false, igInternal("request ig stop", err)
	}
	if !requested {
		return false, newIGError(IGConflict, "Run ini sudah selesai.", nil)
	}
	return true, nil
}

func ListIGRuns(ctx context.Context, repo *store.Repository) ([]IGRun, error) {
	rows, err := repo.IGListRuns(ctx, igRecentRuns)
	if err != nil {
		return nil, igInternal("list ig runs", err)
	}
	positions, err := igQueuePositions(ctx, repo)
	if err != nil {
		return nil, err
	}
	runs := make([]IGRun, 0, len(rows))
	for _, row := range rows {
		runs = append(runs, igRunFrom(row, positions))
	}
	return runs, nil
}

func GetIGRun(ctx context.Context, repo *store.Repository, id int64) (IGRunDetail, error) {
	row, found, err := repo.IGGetRun(ctx, id)
	if err != nil {
		return IGRunDetail{}, igInternal("get ig run", err)
	}
	if !found {
		return IGRunDetail{}, newIGError(IGNotFound, "Run tidak ditemukan", nil)
	}
	positions, err := igQueuePositions(ctx, repo)
	if err != nil {
		return IGRunDetail{}, err
	}
	detail := IGRunDetail{Run: igRunFrom(row, positions)}

	switch detail.Run.Status {
	case igdomain.RunSucceeded, igdomain.RunStopped:
		snapshots, err := repo.IGSnapshotsOfRun(ctx, id)
		if err != nil {
			return IGRunDetail{}, igInternal("snapshots of ig run", err)
		}
		total, err := IGHashtagTotalAt(ctx, repo, row.Hashtag, row.FinishedAt, id, id)
		if err != nil {
			return IGRunDetail{}, err
		}
		detail.Gathered = igGatheredFrom(snapshots, total)
		if detail.Run.Status == igdomain.RunSucceeded {
			detail.Total = &total
		}
	}
	return detail, nil
}

// igViewsRead tells a Reel whose views were read this run from one left
// unchecked (blocked, cancelled, private, ...), which was not refreshed.
func igViewsRead(status string) bool {
	return status == string(igdomain.ReelCounted) || status == string(igdomain.ReelViewsHidden)
}

func igGatheredFrom(snapshots []store.IGSnapshotRow, total IGHashtagTotal) IGRunGathered {
	isNew := map[string]bool{}
	for _, r := range total.Reels {
		isNew[r.Code] = r.New
	}
	g := IGRunGathered{LeftOut: map[igdomain.ReelStatus]int{}}
	for _, s := range snapshots {
		if s.Status == string(igdomain.ReelCounted) && s.PlayCount != nil {
			g.Views += *s.PlayCount
			g.Counted++
		} else {
			g.LeftOut[igdomain.ReelStatus(s.Status)]++
		}
		switch {
		case isNew[s.Code]:
			g.New++
		case igViewsRead(s.Status):
			g.Refreshed++
		}
	}
	return g
}

func igQueuePositions(ctx context.Context, repo *store.Repository) (map[int64]int, error) {
	queued, err := repo.IGRunsWithStatus(ctx, string(igdomain.RunQueued))
	if err != nil {
		return nil, igInternal("queued ig runs", err)
	}
	positions := make(map[int64]int, len(queued))
	for i, r := range queued {
		positions[r.ID] = i + 1
	}
	return positions, nil
}

func igRunFrom(row store.IGRunRow, positions map[int64]int) IGRun {
	return IGRun{
		ID:            row.ID,
		Hashtag:       row.Hashtag,
		Status:        igdomain.RunStatus(row.Status),
		StopReason:    igdomain.StopReason(row.StopReason),
		ErrorMessage:  row.ErrorMessage,
		Step:          row.Step,
		OwnersDone:    row.OwnersDone,
		OwnersTotal:   row.OwnersTotal,
		OwnersSkipped: row.OwnersSkipped,
		ReelsFound:    row.ReelsFound,
		ReelsRead:     row.ReelsRead,
		SearchPages:   row.SearchPages,
		RequestsSent:  row.RequestsSent,
		QueuePosition: positions[row.ID],
		CurrentOwner:  row.CurrentOwner,
		Page:          row.Page,
		StopRequested: row.StopRequestedAt != 0,
		CreatedAt:     row.CreatedAt,
		StartedAt:     row.StartedAt,
		SearchedAt:    row.SearchedAt,
		ProgressAt:    row.ProgressAt,
		FinishedAt:    row.FinishedAt,
	}
}
