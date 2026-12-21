package fbengine

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/igdomain"
)

type Step string

const (
	StepSearch Step = "search"
	StepOwners Step = "owners"
)

var ErrSearchFinished = errors.New("facebook: search ended by a person")

type Progress struct {
	Step         Step
	OwnersDone   int
	OwnersTotal  int
	ReelsFound   int
	ReelsRead    int
	SearchPages  int
	CurrentOwner string
	Page         int
	ActiveOwners []ActiveOwner
}

type ActiveOwner struct {
	OwnerID string
	Owner   string
	Page    int
}

type OwnerEventKind string

const (
	OwnerChecking OwnerEventKind = "checking"
	OwnerDone     OwnerEventKind = "done"
)

type OwnerEvent struct {
	Kind    OwnerEventKind
	OwnerID string
	Owner   string
	Reels   int
}

type Options struct {
	Known       []Reel
	Progress    func(Progress)
	Owner       func(OwnerEvent)
	BeginSearch func(context.Context) (context.Context, func())
}

func Run(ctx context.Context, p facebook.Provider, tag string, limits Limits) (Result, error) {
	return RunWith(ctx, p, tag, limits, Options{})
}

func RunWith(ctx context.Context, p facebook.Provider, tag string, limits Limits, opts Options) (Result, error) {
	if !limits.valid() {
		return Result{}, fmt.Errorf("fbengine: limits must not be negative, and search needs a page limit or an empty-page stop, got %+v", limits)
	}
	report := opts.Progress
	if report == nil {
		report = func(Progress) {}
	}
	event := opts.Owner
	if event == nil {
		event = func(OwnerEvent) {}
	}
	tag = strings.TrimPrefix(tag, "#")
	result := Result{Tag: tag}

	searchCtx := ctx
	endSearch := func() {}
	if opts.BeginSearch != nil {
		searchCtx, endSearch = opts.BeginSearch(ctx)
	}
	report(Progress{Step: StepSearch})
	searchPages := 0
	reels, err := searchReels(searchCtx, p, tag, limits, func(page, found int) {
		searchPages = page
		report(Progress{Step: StepSearch, ReelsFound: found, SearchPages: page})
	})
	endSearch()
	result.Reels = reels
	if cause := context.Cause(ctx); cause != nil {
		return stop(result, cause)
	}
	if err != nil && !errors.Is(err, ErrSearchFinished) {
		return stop(result, err)
	}

	known := opts.Known
	if errors.Is(context.Cause(searchCtx), ErrSearchFinished) {
		known = nil
	}
	groups := groupByOwner(result.Reels, known)
	progress := Progress{Step: StepOwners, ReelsFound: len(result.Reels), SearchPages: searchPages, OwnersTotal: len(groups)}
	if limits.MaxOwnersPerRun > 0 {
		progress.OwnersTotal = min(progress.OwnersTotal, limits.MaxOwnersPerRun)
	}
	report(progress)

	crawl := crawlOwners(ctx, p, groups, limits, &result, &progress, report, event)
	switch {
	case context.Cause(ctx) != nil:
		return stop(result, context.Cause(ctx))
	case crawl.err != nil:
		return stop(result, crawl.err)
	case crawl.ownersLeft:
		return stop(result, facebook.ErrLimitReached)
	}
	return result, nil
}

type ownerUpdate struct {
	owner     ownerTargets
	page      int
	reels     int
	applied   chan struct{}
	finished  bool
	refreshed []Reel
	err       error
}

type crawlOutcome struct {
	err        error
	ownersLeft bool
}

func crawlOwners(ctx context.Context, p facebook.Provider, groups []ownerTargets, limits Limits, result *Result, progress *Progress, report func(Progress), event func(OwnerEvent)) crawlOutcome {
	workersCtx, cancelWorkers := context.WithCancelCause(ctx)
	defer cancelWorkers(nil)

	updates := make(chan ownerUpdate)
	workers := max(1, limits.OwnerWorkers)
	var active []ActiveOwner
	var outcome crawlOutcome
	running := 0

	reportActive := func(current ActiveOwner) {
		progress.CurrentOwner, progress.Page = current.Owner, current.Page
		progress.ActiveOwners = nil
		if len(active) > 0 {
			progress.ActiveOwners = slices.Clone(active)
		}
		report(*progress)
	}
	latest := func() ActiveOwner {
		if len(active) == 0 {
			return ActiveOwner{}
		}
		return active[len(active)-1]
	}

	start := func(g ownerTargets) {
		running++
		event(OwnerEvent{Kind: OwnerChecking, OwnerID: g.owner.ID, Owner: g.owner.Name})
		active = append(active, ActiveOwner{OwnerID: g.owner.ID, Owner: g.owner.Name})
		reportActive(latest())
		go func() {
			refreshed, err := crawlReelsTab(workersCtx, p, g, limits, func(page, reels int) {
				applied := make(chan struct{})
				updates <- ownerUpdate{owner: g, page: page, reels: reels, applied: applied}
				<-applied
			})
			updates <- ownerUpdate{owner: g, finished: true, refreshed: refreshed, err: err}
		}()
	}

	apply := func(u ownerUpdate) {
		i := slices.IndexFunc(active, func(a ActiveOwner) bool { return a.OwnerID == u.owner.owner.ID })
		if !u.finished {
			if i >= 0 {
				active[i].Page = u.page
			}
			progress.ReelsRead += u.reels
			reportActive(ActiveOwner{OwnerID: u.owner.owner.ID, Owner: u.owner.owner.Name, Page: u.page})
			close(u.applied)
			return
		}
		running--
		if i >= 0 {
			active = slices.Delete(active, i, i+1)
		}
		result.Refreshed = append(result.Refreshed, u.refreshed...)
		if u.err != nil {
			if outcome.err == nil {
				outcome.err = u.err
				cancelWorkers(u.err)
			}
			return
		}
		result.OwnersChecked++
		event(OwnerEvent{Kind: OwnerDone, OwnerID: u.owner.owner.ID, Owner: u.owner.owner.Name, Reels: readTargets(u.owner.targets)})
		progress.OwnersDone = result.OwnersChecked
		reportActive(latest())
	}

	next := 0
	for {
		for next < len(groups) && running < workers && workersCtx.Err() == nil && !outcome.ownersLeft {
			if !within(next, limits.MaxOwnersPerRun) {
				outcome.ownersLeft = true
				break
			}
			start(groups[next])
			next++
		}
		if running == 0 {
			return outcome
		}
		apply(<-updates)
	}
}

func readTargets(targets []*Reel) int {
	n := 0
	for _, t := range targets {
		if t.Status == igdomain.ReelCounted || t.Status == igdomain.ReelViewsHidden {
			n++
		}
	}
	return n
}

func stop(result Result, err error) (Result, error) {
	reason, ok := stopReasonFor(err)
	if !ok {
		return result, err
	}
	result.StopReason = reason
	for i := range result.Reels {
		if result.Reels[i].Status == "" {
			result.Reels[i].Status = reason.UncheckedReelStatus()
		}
	}
	return result, nil
}

func stopReasonFor(err error) (igdomain.StopReason, bool) {
	if blocked, ok := errors.AsType[*facebook.BlockedError](err); ok {
		return blocked.Reason, true
	}
	switch {
	case errors.Is(err, facebook.ErrLimitReached):
		return igdomain.StopLimitReached, true
	case errors.Is(err, facebook.ErrUnreachable):
		return igdomain.StopUnreachable, true
	case errors.Is(err, facebook.ErrServerError):
		return igdomain.StopServerError, true
	case errors.Is(err, facebook.ErrStopRequested):
		return igdomain.StopCancelled, true
	default:
		return "", false
	}
}
