package service

import (
	"context"
	"fmt"
	"time"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/store"
)

// Facebook runs use the same service errors (IGError) and hashtag rule as
// Instagram runs: the kinds and messages are the platform's, not Instagram's.

const fbRecentRuns = 20

type FBRun struct {
	ID            int64
	Hashtag       string
	Status        igdomain.RunStatus
	StopReason    igdomain.StopReason
	ErrorMessage  string
	Step          string
	OwnersDone    int
	OwnersTotal   int
	ReelsFound    int
	ReelsRead     int
	SearchPages   int
	RequestsSent  int
	QueuePosition int
	CurrentOwner  string
	Page          int
	Unlimited     bool
	StopRequested bool
	CreatedAt     int64
	StartedAt     int64
	SearchedAt    int64
	ProgressAt    int64
	FinishedAt    int64
}

type FBRunDetail struct {
	Run      FBRun
	Gathered FBRunGathered
	Total    *FBHashtagTotal
}

type FBRunGathered struct {
	Views     int64
	Counted   int
	New       int
	Refreshed int
	LeftOut   map[igdomain.ReelStatus]int
}

// FBRequestLog stores the requests sent to Facebook in fb_request_log; the
// daily cap counts from it.
type FBRequestLog struct {
	repo *store.Repository
}

func NewFBRequestLog(repo *store.Repository) *FBRequestLog {
	return &FBRequestLog{repo: repo}
}

func (l *FBRequestLog) CountSince(ctx context.Context, since time.Time) (int, error) {
	return l.repo.FBCountRequestsSince(ctx, since.Unix())
}

func (l *FBRequestLog) Record(ctx context.Context, r facebook.RequestRecord) error {
	return l.repo.FBInsertRequestLog(ctx, store.FBRequestLogEntry{
		Endpoint:   string(r.Endpoint),
		Status:     r.Status,
		Outcome:    string(r.Outcome),
		Detail:     r.Detail,
		MetaError:  r.MetaError,
		DurationMS: r.Duration.Milliseconds(),
		CreatedAt:  r.At.Unix(),
	})
}

func StartFBRun(ctx context.Context, repo *store.Repository, tag string, unlimited bool, now time.Time) (int64, error) {
	hashtag, err := NormalizeIGHashtag(tag)
	if err != nil {
		return 0, err
	}
	id, created, err := repo.FBCreateRun(ctx, hashtag, unlimited, now.Unix())
	if err != nil {
		return 0, igInternal("start fb run", err)
	}
	if !created {
		return 0, newIGError(IGConflict, fmt.Sprintf("#%s sudah ada di antrean atau sedang berjalan.", hashtag), nil)
	}
	return id, nil
}

// StopFBRun ends a queued run at once (it reports false: nothing to signal) or
// asks a running run to stop (true: the runner must be told).
func StopFBRun(ctx context.Context, repo *store.Repository, id int64, now time.Time) (bool, error) {
	row, found, err := repo.FBGetRun(ctx, id)
	if err != nil {
		return false, igInternal("get fb run", err)
	}
	if !found {
		return false, newIGError(IGNotFound, "Run tidak ditemukan", nil)
	}
	if row.Status == string(igdomain.RunQueued) {
		stopped, err := repo.FBStopQueuedRun(ctx, id, string(igdomain.StopCancelled), now.Unix())
		if err != nil {
			return false, igInternal("stop queued fb run", err)
		}
		if stopped {
			return false, nil
		}
	}
	requested, err := repo.FBRequestStop(ctx, id, now.Unix())
	if err != nil {
		return false, igInternal("request fb stop", err)
	}
	if !requested {
		return false, newIGError(IGConflict, "Run ini sudah selesai.", nil)
	}
	return true, nil
}

func ListFBRuns(ctx context.Context, repo *store.Repository) ([]FBRun, error) {
	rows, err := repo.FBListRuns(ctx, fbRecentRuns)
	if err != nil {
		return nil, igInternal("list fb runs", err)
	}
	positions, err := fbQueuePositions(ctx, repo)
	if err != nil {
		return nil, err
	}
	runs := make([]FBRun, 0, len(rows))
	for _, row := range rows {
		runs = append(runs, fbRunFrom(row, positions))
	}
	return runs, nil
}

func GetFBRun(ctx context.Context, repo *store.Repository, id int64) (FBRunDetail, error) {
	row, found, err := repo.FBGetRun(ctx, id)
	if err != nil {
		return FBRunDetail{}, igInternal("get fb run", err)
	}
	if !found {
		return FBRunDetail{}, newIGError(IGNotFound, "Run tidak ditemukan", nil)
	}
	positions, err := fbQueuePositions(ctx, repo)
	if err != nil {
		return FBRunDetail{}, err
	}
	detail := FBRunDetail{Run: fbRunFrom(row, positions)}

	switch detail.Run.Status {
	case igdomain.RunSucceeded, igdomain.RunStopped:
		snapshots, err := repo.FBSnapshotsOfRun(ctx, id)
		if err != nil {
			return FBRunDetail{}, igInternal("snapshots of fb run", err)
		}
		total, err := FBHashtagTotalAt(ctx, repo, row.Hashtag, row.FinishedAt, id)
		if err != nil {
			return FBRunDetail{}, err
		}
		detail.Gathered = fbGatheredFrom(snapshots, total)
		if detail.Run.Status == igdomain.RunSucceeded {
			detail.Total = &total
		}
	}
	return detail, nil
}

func fbGatheredFrom(snapshots []store.FBSnapshotRow, total FBHashtagTotal) FBRunGathered {
	isNew := map[string]bool{}
	for _, r := range total.Reels {
		isNew[r.VideoID] = r.New
	}
	g := FBRunGathered{LeftOut: map[igdomain.ReelStatus]int{}}
	for _, s := range snapshots {
		if s.Status == string(igdomain.ReelCounted) && s.PlayCount != nil {
			g.Views += *s.PlayCount
			g.Counted++
		} else {
			g.LeftOut[igdomain.ReelStatus(s.Status)]++
		}
		if isNew[s.VideoID] {
			g.New++
		} else {
			g.Refreshed++
		}
	}
	return g
}

func fbQueuePositions(ctx context.Context, repo *store.Repository) (map[int64]int, error) {
	queued, err := repo.FBRunsWithStatus(ctx, string(igdomain.RunQueued))
	if err != nil {
		return nil, igInternal("queued fb runs", err)
	}
	positions := make(map[int64]int, len(queued))
	for i, r := range queued {
		positions[r.ID] = i + 1
	}
	return positions, nil
}

func fbRunFrom(row store.FBRunRow, positions map[int64]int) FBRun {
	return FBRun{
		ID:            row.ID,
		Hashtag:       row.Hashtag,
		Status:        igdomain.RunStatus(row.Status),
		StopReason:    igdomain.StopReason(row.StopReason),
		ErrorMessage:  row.ErrorMessage,
		Step:          row.Step,
		OwnersDone:    row.OwnersDone,
		OwnersTotal:   row.OwnersTotal,
		ReelsFound:    row.ReelsFound,
		ReelsRead:     row.ReelsRead,
		SearchPages:   row.SearchPages,
		RequestsSent:  row.RequestsSent,
		QueuePosition: positions[row.ID],
		CurrentOwner:  row.CurrentOwner,
		Page:          row.Page,
		Unlimited:     row.Unlimited,
		StopRequested: row.StopRequestedAt != 0,
		CreatedAt:     row.CreatedAt,
		StartedAt:     row.StartedAt,
		SearchedAt:    row.SearchedAt,
		ProgressAt:    row.ProgressAt,
		FinishedAt:    row.FinishedAt,
	}
}
