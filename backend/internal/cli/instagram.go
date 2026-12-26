package cli

import (
	"context"
	"log/slog"
	"os"
	"time"

	"meta-hashtag-views/internal/api"
	"meta-hashtag-views/internal/config"
	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

func startIGRunner(ctx context.Context, cfg config.Config, repo *store.Repository, logger *slog.Logger) (api.InstagramRuns, <-chan struct{}, error) {
	done := make(chan struct{})
	runs := api.InstagramRuns{Wake: func() {}, Stop: func(int64) {}}

	if err := service.FailInterruptedIGRuns(ctx, repo, time.Now()); err != nil {
		close(done)
		return runs, done, err
	}

	ig, err := config.LoadInstagram(config.InstagramConfigPath(cfg.ProjectRoot), os.Getenv)
	if err != nil {
		logger.Warn("instagram config not ready, runs cannot start", "error", err)
		runs.Unavailable = "Konfigurasi Instagram belum siap. Minta developer menjalankan make ig-probe-check."
		close(done)
		return runs, done, nil
	}

	sessionPath := config.SessionPath(cfg.DBPath)
	if _, err := ig.UseSavedSession(sessionPath); err != nil {
		logger.Warn("the saved Instagram session could not be read", "error", err)
	}
	client := instagram.NewWebClient(ig.Web, ig.Cookie, service.NewIGRequestLog(repo))
	client.KeepSessionWith(func(session instagram.SessionCookie) {
		if err := ig.SaveSession(sessionPath, session); err != nil {
			logger.Warn("Instagram sent a newer session, but it could not be saved; the next start uses the older one", "error", err)
		}
	})
	newProvider := func() service.IGRunProvider { return client.NewRun() }
	runner := service.NewIGRunner(repo, newProvider, ig.Limits)
	runs.Wake = runner.Wake
	runs.Stop = runner.Stop
	runs.FinishSearch = runner.FinishSearch
	runs.Events = runner.Events
	runs.ActiveOwners = runner.ActiveOwners
	go func() {
		defer close(done)
		runner.Loop(ctx)
	}()
	logger.Info("instagram runner started", "concurrency", ig.Web.Concurrency)
	return runs, done, nil
}
