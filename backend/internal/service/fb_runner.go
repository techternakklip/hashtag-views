package service

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/fbengine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/store"
)

const fbInterruptedRunMessage = "Server berhenti saat run berjalan. Mulai run lagi."

const fbRecentEvents = 5

const fbMaxActiveRuns = 3

type FBRunEvent struct {
	At      int64
	Kind    string
	OwnerID string
	Owner   string
	Reels   int
}

type FBActiveOwner struct {
	OwnerID string
	Owner   string
	Page    int
}

type FBRunProvider interface {
	facebook.Provider
	RequestsSent() int
}

type fbLiveRun struct {
	stop         context.CancelCauseFunc
	cancelSearch context.CancelCauseFunc
}

type FBRunner struct {
	repo        *store.Repository
	newProvider func() FBRunProvider
	limits      fbengine.Limits
	now         func() time.Time
	wake        chan struct{}
	runs        sync.WaitGroup

	mu     sync.Mutex
	live   map[int64]*fbLiveRun
	events map[int64][]FBRunEvent
	active map[int64][]FBActiveOwner
}

func NewFBRunner(repo *store.Repository, newProvider func() FBRunProvider, limits fbengine.Limits) *FBRunner {
	return &FBRunner{
		repo:        repo,
		newProvider: newProvider,
		limits:      limits,
		now:         time.Now,
		wake:        make(chan struct{}, 1),
		live:        map[int64]*fbLiveRun{},
		events:      map[int64][]FBRunEvent{},
		active:      map[int64][]FBActiveOwner{},
	}
}

func (r *FBRunner) ActiveOwners(id int64) []FBActiveOwner {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]FBActiveOwner(nil), r.active[id]...)
}

func (r *FBRunner) setActiveOwners(id int64, owners []fbengine.ActiveOwner) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(owners) == 0 {
		delete(r.active, id)
		return
	}
	active := make([]FBActiveOwner, len(owners))
	for i, o := range owners {
		active[i] = FBActiveOwner{OwnerID: o.OwnerID, Owner: o.Owner, Page: o.Page}
	}
	r.active[id] = active
}

func FailInterruptedFBRuns(ctx context.Context, repo *store.Repository, now time.Time) error {
	n, err := repo.FBFailRunningRuns(ctx, fbInterruptedRunMessage, now.Unix())
	if err != nil {
		return err
	}
	if n > 0 {
		slog.Warn("facebook runs left running by a stopped server marked failed", "runs", n)
	}
	return nil
}

func (r *FBRunner) Events(id int64) []FBRunEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]FBRunEvent(nil), r.events[id]...)
}

func (r *FBRunner) addEvent(id int64, e FBRunEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	events := append(r.events[id], e)
	r.events[id] = events[max(0, len(events)-fbRecentEvents):]
}

func (r *FBRunner) register(ctx context.Context, id int64) (context.Context, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.live[id]; ok {
		return nil, false
	}
	runCtx, stop := context.WithCancelCause(ctx)
	r.live[id] = &fbLiveRun{stop: stop}
	return runCtx, true
}

func (r *FBRunner) forgetRun(id int64) {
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

func (r *FBRunner) activeRuns() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.live)
}

func (r *FBRunner) haltAll(ctx context.Context, blockedID int64, reason igdomain.StopReason) error {
	cause := fmt.Errorf("another run was blocked: %w", &facebook.BlockedError{Reason: reason})
	r.mu.Lock()
	defer r.mu.Unlock()
	for id, live := range r.live {
		if id != blockedID {
			live.stop(cause)
			live.cancelSearch = nil
		}
	}
	queued, err := r.repo.FBRunsWithStatus(ctx, string(igdomain.RunQueued))
	if err != nil {
		return err
	}
	at := r.now().Unix()
	for _, run := range queued {
		if _, err := r.repo.FBStopQueuedRun(ctx, run.ID, string(reason), at); err != nil {
			return err
		}
	}
	return nil
}

const (
	fbRequestLogKeep = 30 * 24 * time.Hour
	fbPruneEvery     = 6 * time.Hour
)

func PruneFBRequestLog(ctx context.Context, repo *store.Repository, now time.Time) error {
	n, err := repo.FBDeleteRequestLogBefore(ctx, now.Add(-fbRequestLogKeep).Unix())
	if err != nil {
		return err
	}
	if n > 0 {
		slog.Info("old facebook request log rows removed", "rows", n)
	}
	return nil
}

func (r *FBRunner) Wake() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *FBRunner) Stop(id int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if live := r.live[id]; live != nil {
		live.stop(facebook.ErrStopRequested)
		live.cancelSearch = nil
	}
}

func (r *FBRunner) FinishSearch(ctx context.Context, id int64) error {
	r.mu.Lock()
	if live := r.live[id]; live != nil && live.cancelSearch != nil {
		live.cancelSearch(fbengine.ErrSearchFinished)
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()

	_, found, err := r.repo.FBGetRun(ctx, id)
	if err != nil {
		return igInternal("get fb run", err)
	}
	if !found {
		return newIGError(IGNotFound, "Run tidak ditemukan", nil)
	}
	return newIGError(IGConflict, "Run ini sudah keluar dari tahap pencarian atau belum dimulai.", nil)
}

func (r *FBRunner) beginSearch(id int64) func(context.Context) (context.Context, func()) {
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

func (r *FBRunner) Loop(ctx context.Context) {
	defer r.runs.Wait()
	var pruned time.Time
	for {
		if now := r.now(); now.Sub(pruned) >= fbPruneEvery {
			if err := PruneFBRequestLog(ctx, r.repo, now); err != nil {
				slog.Error("facebook request log", "error", err)
			}
			pruned = now
		}
		if err := r.StartQueued(ctx); err != nil {
			slog.Error("facebook runner", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-r.wake:
		case <-time.After(time.Minute):
		}
	}
}

func (r *FBRunner) StartQueued(ctx context.Context) error {
	queued, err := r.repo.FBRunsWithStatus(ctx, string(igdomain.RunQueued))
	if err != nil {
		return err
	}
	for _, run := range queued {
		if ctx.Err() != nil || r.activeRuns() >= fbMaxActiveRuns {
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
				slog.Error("facebook runner", "run", run.ID, "error", err)
			}
		}()
	}
	return nil
}

func (r *FBRunner) RunNext(ctx context.Context) (bool, error) {
	queued, err := r.repo.FBRunsWithStatus(ctx, string(igdomain.RunQueued))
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

func (r *FBRunner) execute(ctx, runCtx context.Context, run store.FBRunRow) error {
	defer r.forgetRun(run.ID)
	now := r.now()
	started, err := r.repo.FBStartRun(ctx, run.ID, now.Unix())
	if err != nil || !started {
		return err
	}
	known, err := fbKnownReels(ctx, r.repo, run.Hashtag, now)
	if err != nil {
		return r.fail(ctx, run.ID, 0, err)
	}

	limits := r.limits
	provider := r.newProvider()
	report := func(p fbengine.Progress) {
		r.setActiveOwners(run.ID, p.ActiveOwners)
		at := r.now().Unix()
		progress := store.FBRunProgress{
			Step: string(p.Step), OwnersDone: p.OwnersDone, OwnersTotal: p.OwnersTotal,
			ReelsFound: p.ReelsFound, ReelsRead: p.ReelsRead, SearchPages: p.SearchPages,
			RequestsSent: provider.RequestsSent(), CurrentOwner: p.CurrentOwner, Page: p.Page, At: at,
		}
		if p.Step == fbengine.StepOwners {
			progress.SearchedAt = at
		}
		if err := r.repo.FBUpdateRunProgress(ctx, run.ID, progress); err != nil {
			slog.Error("facebook runner: progress", "run", run.ID, "error", err)
		}
	}
	owner := func(e fbengine.OwnerEvent) {
		r.addEvent(run.ID, FBRunEvent{At: r.now().Unix(), Kind: string(e.Kind), OwnerID: e.OwnerID, Owner: e.Owner, Reels: e.Reels})
	}
	result, runErr := fbengine.RunWith(runCtx, provider, run.Hashtag, limits, fbengine.Options{
		Known: known, Progress: report, Owner: owner, BeginSearch: r.beginSearch(run.ID),
	})
	if runErr != nil {
		return r.fail(ctx, run.ID, provider.RequestsSent(), runErr)
	}
	if result.StopReason.IsBlock() && context.Cause(runCtx) == nil {
		if err := r.haltAll(context.WithoutCancel(ctx), run.ID, result.StopReason); err != nil {
			slog.Error("facebook runner: stop the other runs after a block", "run", run.ID, "error", err)
		}
	}
	if err := r.store(context.WithoutCancel(ctx), run, result, provider.RequestsSent()); err != nil {
		return r.fail(ctx, run.ID, provider.RequestsSent(), fmt.Errorf("store the run's result: %w", err))
	}
	return nil
}

func (r *FBRunner) store(ctx context.Context, run store.FBRunRow, result fbengine.Result, requests int) error {
	at := r.now().Unix()
	snapshots := make([]store.FBSnapshotRow, 0, len(result.Reels)+len(result.Refreshed))
	for _, reel := range result.Reels {
		snapshots = append(snapshots, fbSnapshotOf(run, reel, igdomain.SourceSearch, at))
	}
	for _, reel := range result.Refreshed {
		snapshots = append(snapshots, fbSnapshotOf(run, reel, igdomain.SourceRefresh, at))
	}
	end := store.FBRunEnd{Status: string(igdomain.RunSucceeded), RequestsSent: requests, FinishedAt: at}
	if result.Stopped() {
		end.Status, end.StopReason = string(igdomain.RunStopped), string(result.StopReason)
	}
	return r.repo.FBFinishRunWithSnapshots(ctx, run.ID, end, snapshots)
}

func (r *FBRunner) fail(ctx context.Context, runID int64, requests int, cause error) error {
	message := "Run gagal karena kesalahan sistem. Mulai run lagi; kalau terulang, beri tahu developer."
	if ctx.Err() != nil {
		message = fbInterruptedRunMessage
	} else {
		slog.Error("facebook run failed", "run", runID, "error", cause)
	}
	err := r.repo.FBFinishRun(context.WithoutCancel(ctx), runID, store.FBRunEnd{
		Status: string(igdomain.RunFailed), ErrorMessage: message, RequestsSent: requests, FinishedAt: r.now().Unix(),
	})
	if err != nil {
		return fmt.Errorf("mark facebook run %d failed: %w", runID, err)
	}
	return nil
}

func fbKnownReels(ctx context.Context, repo *store.Repository, hashtag string, now time.Time) ([]fbengine.Reel, error) {
	states, err := repo.FBReelStates(ctx, hashtag, store.FBAllRuns)
	if err != nil {
		return nil, err
	}
	known := make([]fbengine.Reel, 0, len(states))
	for _, st := range states {
		s := st.Latest
		known = append(known, fbengine.Reel{
			VideoID: s.VideoID, PostID: s.PostID, Caption: s.Caption, CreatedAt: s.PostedAt, Permalink: s.Permalink,
			Owner: facebook.Owner{ID: s.OwnerID, Name: s.OwnerName},
		})
	}
	return known, nil
}

func fbSnapshotOf(run store.FBRunRow, reel fbengine.Reel, source igdomain.SnapshotSource, at int64) store.FBSnapshotRow {
	return store.FBSnapshotRow{
		RunID: run.ID, Hashtag: run.Hashtag, VideoID: reel.VideoID, PostID: reel.PostID, OwnerID: reel.Owner.ID,
		OwnerName: reel.Owner.Name, Caption: reel.Caption, PostedAt: reel.CreatedAt, Permalink: reel.Permalink,
		PlayCount: reel.PlayCount, PlayCountLabel: reel.Label, Status: string(reel.Status), Source: string(source), CreatedAt: at,
	}
}
