package cli

import (
	"context"
	"log/slog"
	"os"
	"time"

	"meta-hashtag-views/internal/api"
	"meta-hashtag-views/internal/config"
	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

// startFBRunner starts the Facebook runner: one run at a time, with the dummy
// account's cookie, kept fresh in data/facebook-session.
func startFBRunner(ctx context.Context, cfg config.Config, repo *store.Repository, logger *slog.Logger) (api.FacebookRuns, <-chan struct{}, error) {
	done := make(chan struct{})
	runs := api.FacebookRuns{Wake: func() {}, Stop: func(int64) {}}

	if err := service.FailInterruptedFBRuns(ctx, repo, time.Now()); err != nil {
		close(done)
		return runs, done, err
	}

	fb, err := config.LoadFacebook(config.FacebookConfigPath(cfg.ProjectRoot), os.Getenv)
	if err != nil {
		logger.Warn("facebook config not ready, runs cannot start", "error", err)
		runs.Unavailable = "Konfigurasi Facebook belum siap. Minta developer menjalankan make fb-probe-check."
		close(done)
		return runs, done, nil
	}

	sessionPath := config.FacebookSessionPath(cfg.DBPath)
	if _, err := fb.UseSavedSession(sessionPath); err != nil {
		logger.Warn("the saved Facebook session could not be read", "error", err)
	}
	client := facebook.NewWebClient(fb.Web, fb.Cookie, service.NewFBRequestLog(repo))
	client.KeepSessionWith(func(session facebook.SessionCookie) {
		if err := fb.SaveSession(sessionPath, session); err != nil {
			logger.Warn("Facebook sent a newer session, but it could not be saved; the next start uses the older one", "error", err)
		}
	})
	newProvider := func(unlimited bool) service.FBRunProvider {
		if unlimited {
			return client.NewUnlimitedRun()
		}
		return client.NewRun()
	}
	runner := service.NewFBRunner(repo, newProvider, fb.Limits)
	runs.Unlimited = fb.Unlimited
	runs.Wake = runner.Wake
	runs.Stop = runner.Stop
	runs.FinishSearch = runner.FinishSearch
	runs.Events = runner.Events
	runs.ActiveOwners = runner.ActiveOwners
	go func() {
		defer close(done)
		runner.Loop(ctx)
	}()
	logger.Info("facebook runner started", "unlimited", fb.Unlimited, "concurrency", fb.Web.Concurrency)
	return runs, done, nil
}
