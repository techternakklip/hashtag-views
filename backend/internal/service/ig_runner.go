package service

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"meta-hashtag-views/internal/engine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/store"
)

const igInterruptedRunMessage = "Server berhenti saat run berjalan. Mulai run lagi."

const igRecentEvents = 5

const igMaxActiveRuns = 3

type IGRunEvent struct {
	At    int64
	Kind  string
	Owner string
	Reels int
}

type IGActiveOwner struct {
	Owner string
	Page  int
}

type IGRunProvider interface {
	instagram.Provider
	RequestsSent() int
}

type igLiveRun struct {
	stop         context.CancelCauseFunc
	cancelSearch context.CancelCauseFunc
}

type IGRunner struct {
	repo        *store.Repository
	newProvider func() IGRunProvider
	limits      engine.Limits
	now         func() time.Time
	wake        chan struct{}
	runs        sync.WaitGroup

	mu     sync.Mutex
	live   map[int64]*igLiveRun
	events map[int64][]IGRunEvent
	active map[int64][]IGActiveOwner
}

func NewIGRunner(repo *store.Repository, newProvider func() IGRunProvider, limits engine.Limits) *IGRunner {
	return &IGRunner{
		repo:        repo,
		newProvider: newProvider,
		limits:      limits,
		now:         time.Now,
		wake:        make(chan struct{}, 1),
		live:        map[int64]*igLiveRun{},
		events:      map[int64][]IGRunEvent{},
		active:      map[int64][]IGActiveOwner{},
	}
}

func (r *IGRunner) ActiveOwners(id int64) []IGActiveOwner {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]IGActiveOwner(nil), r.active[id]...)
}

func (r *IGRunner) setActiveOwners(id int64, owners []engine.ActiveOwner) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(owners) == 0 {
		delete(r.active, id)
		return
	}
	active := make([]IGActiveOwner, len(owners))
	for i, o := range owners {
		active[i] = IGActiveOwner{Owner: o.Owner, Page: o.Page}
	}
	r.active[id] = active
}

func (r *IGRunner) Events(id int64) []IGRunEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]IGRunEvent(nil), r.events[id]...)
}

func (r *IGRunner) addEvent(id int64, e IGRunEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	events := append(r.events[id], e)
	r.events[id] = events[max(0, len(events)-igRecentEvents):]
}

func (r *IGRunner) register(ctx context.Context, id int64) (context.Context, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.live[id]; ok {
		return nil, false
	}
	runCtx, stop := context.WithCancelCause(ctx)
	r.live[id] = &igLiveRun{stop: stop}
	return runCtx, true
}

func (r *IGRunner) forgetRun(id int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if live := r.live[id]; live != nil {
		live.stop(nil)
	}
	delete(r.live, id)
	delete(r.events, id)
	delete(r.active, id)
	r.Wake()
}

func (r *IGRunner) activeRuns() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.live)
}

func (r *IGRunner) haltAll(ctx context.Context, blockedID int64, reason igdomain.StopReason) error {
	cause := fmt.Errorf("another run was blocked: %w", &instagram.BlockedError{Reason: reason})
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, live := range r.live {
		if id != blockedID {
			live.stop(cause)
			live.cancelSearch = nil
		}
	}
	queued, err := r.repo.IGRunsWithStatus(ctx, string(igdomain.RunQueued))
	if err != nil {
		return err
	}
	at := r.now().Unix()
	for _, run := range queued {
		if _, err := r.repo.IGStopQueuedRun(ctx, run.ID, string(reason), at); err != nil {
			return err
		}
	}
	return nil
}

// The request log only feeds ig-probe's last-24-hours count; rows older than
// igRequestLogKeep are removed, checked every igPruneEvery.
const (
	igRequestLogKeep = 30 * 24 * time.Hour
	igPruneEvery     = 6 * time.Hour
)

func PruneIGRequestLog(ctx context.Context, repo *store.Repository, now time.Time) error {
	n, err := repo.IGDeleteRequestLogBefore(ctx, now.Add(-igRequestLogKeep).Unix())
	if err != nil {
		return err
	}
	if n > 0 {
		slog.Info("old instagram request log rows removed", "rows", n)
	}
	return nil
}

func FailInterruptedIGRuns(ctx context.Context, repo *store.Repository, now time.Time) error {
	n, err := repo.IGFailRunningRuns(ctx, igInterruptedRunMessage, now.Unix())
	if err != nil {
		return err
	}
	if n > 0 {
		slog.Warn("instagram runs left running by a stopped server marked failed", "runs", n)
	}
	return nil
}

func (r *IGRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *IGRunner) Stop(id int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if live := r.live[id]; live != nil {
		live.stop(instagram.ErrStopRequested)
		live.cancelSearch = nil
	}
}

func (r *IGRunner) FinishSearch(ctx context.Context, id int64) error {
	r.mu.Lock()
	if live := r.live[id]; live != nil && live.cancelSearch != nil {
		live.cancelSearch(engine.ErrSearchFinished)
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()

	_, found, err := r.repo.IGGetRun(ctx, id)
	if err != nil {
		return igInternal("get ig run", err)
	}
	if !found {
		return newIGError(IGNotFound, "Run tidak ditemukan", nil)
	}
	return newIGError(IGConflict, "Run ini sudah keluar dari tahap pencarian atau belum dimulai.", nil)
}

func (r *IGRunner) beginSearch(id int64) func(context.Context) (context.Context, func()) {
	return func(ctx context.Context) (context.Context, func()) {
		searchCtx, cancel := context.WithCancelCause(ctx)
		r.mu.Lock()
		if live := r.live[id]; live != nil && ctx.Err() == nil {
			live.cancelSearch = cancel
		}
		r.mu.Unlock()
		return searchCtx, func() {
			r.mu.Lock()
			defer r.mu.Unlock()
			if live := r.live[id]; live != nil {
				live.cancelSearch = nil
			}
			cancel(nil)
		}
	}
}

func (r *IGRunner) Loop(ctx context.Context) {
	defer r.runs.Wait()
	var pruned time.Time
	for {
		if now := r.now(); now.Sub(pruned) >= igPruneEvery {
			if err := PruneIGRequestLog(ctx, r.repo, now); err != nil {
				slog.Error("instagram request log", "error", err)
			}
			pruned = now
		}
		if err := r.StartQueued(ctx); err != nil {
			slog.Error("instagram runner", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-time.After(time.Minute):
		}
	}
}

func (r *IGRunner) StartQueued(ctx context.Context) error {
	queued, err := r.repo.IGRunsWithStatus(ctx, string(igdomain.RunQueued))
	if err != nil {
		return err
	}
	for _, run := range queued {
		if ctx.Err() != nil || r.activeRuns() >= igMaxActiveRuns {
			return nil
		}
		runCtx, ok := r.register(ctx, run.ID)
		if !ok {
			continue
		}
		r.runs.Add(1)
		go func() {
			defer r.runs.Done()
			if err := r.execute(ctx, runCtx, run); err != nil {
				slog.Error("instagram runner", "run", run.ID, "error", err)
			}
		}()
	}
	return nil
}

func (r *IGRunner) RunNext(ctx context.Context) (bool, error) {
	queued, err := r.repo.IGRunsWithStatus(ctx, string(igdomain.RunQueued))
	if err != nil || len(queued) == 0 {
		return false, err
	}
	run := queued[0]
	runCtx, ok := r.register(ctx, run.ID)
	if !ok {
		return false, nil
	}
	return true, r.execute(ctx, runCtx, run)
}

func (r *IGRunner) execute(ctx, runCtx context.Context, run store.IGRunRow) error {
	defer r.forgetRun(run.ID)
	now := r.now()
	started, err := r.repo.IGStartRun(ctx, run.ID, now.Unix())
	if err != nil || !started {
		return err
	}
	known, err := igKnownReels(ctx, r.repo, run.Hashtag, now)
	if err != nil {
		return r.fail(ctx, run.ID, 0, err)
	}

	limits := r.limits
	provider := r.newProvider()
	report := func(p engine.Progress) {
		r.setActiveOwners(run.ID, p.ActiveOwners)
		at := r.now().Unix()
		progress := store.IGRunProgress{
			Step: string(p.Step), OwnersDone: p.OwnersDone, OwnersTotal: p.OwnersTotal, OwnersSkipped: p.OwnersSkipped,
			ReelsFound: p.ReelsFound, ReelsRead: p.ReelsRead, SearchPages: p.SearchPages,
			RequestsSent: provider.RequestsSent(), CurrentOwner: p.CurrentOwner, Page: p.Page, At: at,
		}
		if p.Step == engine.StepOwners {
			progress.SearchedAt = at
		}
		if err := r.repo.IGUpdateRunProgress(ctx, run.ID, progress); err != nil {
			slog.Error("instagram runner: progress", "run", run.ID, "error", err)
		}
	}
	owner := func(e engine.OwnerEvent) {
		r.addEvent(run.ID, IGRunEvent{At: r.now().Unix(), Kind: string(e.Kind), Owner: e.Owner, Reels: e.Reels})
	}
	result, runErr := engine.RunWith(runCtx, provider, run.Hashtag, limits, engine.Options{
		Known: known, Progress: report, Owner: owner, BeginSearch: r.beginSearch(run.ID),
	})
	if runErr != nil {
		return r.fail(ctx, run.ID, provider.RequestsSent(), runErr)
	}
	if result.StopReason.IsBlock() && context.Cause(runCtx) == nil {
		if err := r.haltAll(context.WithoutCancel(ctx), run.ID, result.StopReason); err != nil {
			slog.Error("instagram runner: stop the other runs after a block", "run", run.ID, "error", err)
		}
	}
	if err := r.store(context.WithoutCancel(ctx), run, result, provider.RequestsSent()); err != nil {
		return r.fail(ctx, run.ID, provider.RequestsSent(), fmt.Errorf("store the run's result: %w", err))
	}
	return nil
}

func (r *IGRunner) store(ctx context.Context, run store.IGRunRow, result engine.Result, requests int) error {
	at := r.now().Unix()
	snapshots := make([]store.IGSnapshotRow, 0, len(result.Reels)+len(result.Refreshed))
	for _, reel := range result.Reels {
		snapshots = append(snapshots, igSnapshotOf(run, reel, igdomain.SourceSearch, at))
	}
	for _, reel := range result.Refreshed {
		snapshots = append(snapshots, igSnapshotOf(run, reel, igdomain.SourceRefresh, at))
	}
	end := store.IGRunEnd{Status: string(igdomain.RunSucceeded), RequestsSent: requests, FinishedAt: at}
	if result.Stopped() {
		end.Status, end.StopReason = string(igdomain.RunStopped), string(result.StopReason)
	}
	return r.repo.IGFinishRunWithSnapshots(ctx, run.ID, end, snapshots)
}

func (r *IGRunner) fail(ctx context.Context, runID int64, requests int, cause error) error {
	message := "Run gagal karena kesalahan sistem. Mulai run lagi; kalau terulang, beri tahu developer."
	if ctx.Err() != nil {
		message = igInterruptedRunMessage
	} else {
		slog.Error("instagram run failed", "run", runID, "error", cause)
	}
	err := r.repo.IGFinishRun(context.WithoutCancel(ctx), runID, store.IGRunEnd{
		Status: string(igdomain.RunFailed), ErrorMessage: message, RequestsSent: requests, FinishedAt: r.now().Unix(),
	})
	if err != nil {
		return fmt.Errorf("mark instagram run %d failed: %w", runID, err)
	}
	return nil
}

func igKnownReels(ctx context.Context, repo *store.Repository, hashtag string, now time.Time) ([]engine.Reel, error) {
	states, err := repo.IGReelStates(ctx, hashtag, store.IGAllRuns)
	if err != nil {
		return nil, err
	}
	known := make([]engine.Reel, 0, len(states))
	for _, st := range states {
		s := st.Latest
		known = append(known, engine.Reel{
			Code: s.Code, PK: s.PK, Caption: s.Caption, TakenAt: s.TakenAt,
			Owner: instagram.Owner{ID: s.OwnerID, Username: s.OwnerUsername},
		})
	}
	return known, nil
}

func igSnapshotOf(run store.IGRunRow, reel engine.Reel, source igdomain.SnapshotSource, at int64) store.IGSnapshotRow {
	return store.IGSnapshotRow{
		RunID: run.ID, Hashtag: run.Hashtag, Code: reel.Code, PK: reel.PK, OwnerID: reel.Owner.ID,
		OwnerUsername: reel.Owner.Username, Caption: reel.Caption, TakenAt: reel.TakenAt, PlayCount: reel.PlayCount,
		Status: string(reel.Status), Source: string(source), CreatedAt: at,
	}
}
