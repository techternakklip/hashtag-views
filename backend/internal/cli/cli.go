package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"meta-hashtag-views/internal/api"
	"meta-hashtag-views/internal/config"
	"meta-hashtag-views/internal/domain"
	"meta-hashtag-views/internal/store"
)

func Run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printUsage(stdout)
		return nil
	}

	cmd := args[0]
	rest := args[1:]
	if cmd == "-h" || cmd == "--help" || cmd == "help" {
		printUsage(stdout)
		return nil
	}

	cfg := config.Load()
	db, err := store.OpenSQLite(cfg.DBPath)
	if err != nil {
		return err
	}
	defer db.Close()

	repo := store.NewRepository(db)

	switch cmd {
	case "serve":
		return runServe(cfg, repo, rest, stdout, stderr)
	case "ig-probe":
		return runIGProbe(cfg, repo, rest, stdout, stderr)
	case "fb-probe":
		return runFBProbe(cfg, repo, rest, stdout, stderr)
	default:
		printUsage(stderr)
		return fmt.Errorf("subcommand tidak dikenal: %q", cmd)
	}
}

func runServe(cfg config.Config, repo *store.Repository, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(stderr)
	host := fs.String("host", cfg.Host, "HTTP server bind host")
	port := fs.String("port", cfg.Port, "HTTP server port")
	if err := fs.Parse(args); err != nil {
		return err
	}

	logger := slog.New(slog.NewTextHandler(stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	handler := api.NewHandler(repo).
		WithEnabledPlatforms(cfg.EnabledPlatforms).
		WithLogger(logger)
	noRunner := make(chan struct{})
	close(noRunner)
	var igDone, fbDone <-chan struct{} = noRunner, noRunner
	stopRunners := func() {
		stop()
		<-igDone
		<-fbDone
	}
	if slices.Contains(cfg.EnabledPlatforms, string(domain.PlatformInstagram)) {
		igRuns, done, err := startIGRunner(ctx, cfg, repo, logger)
		if err != nil {
			return err
		}
		handler.WithInstagram(igRuns)
		igDone = done
	}
	if slices.Contains(cfg.EnabledPlatforms, string(domain.PlatformFacebook)) {
		fbRuns, done, err := startFBRunner(ctx, cfg, repo, logger)
		if err != nil {
			stopRunners()
			return err
		}
		handler.WithFacebook(fbRuns)
		fbDone = done
	}
	router := api.NewRouter(handler, api.RouterOptions{
		AllowedOrigin:   cfg.FrontendOrigin,
		FrontendDistDir: cfg.FrontendDistDir,
		Logger:          logger,
	})

	listenAddr := formatListenAddr(*host, *port)
	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("Meta Hashtag Views API listening",
			"addr", formatLogURL(listenAddr),
			"db_path", cfg.DBPath,
			"enabled_platforms", cfg.EnabledPlatforms,
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		stopRunners()
		return err
	case <-ctx.Done():
		logger.Info("shutting down HTTP server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		err := srv.Shutdown(shutdownCtx)
		stopRunners()
		return err
	}
}

func formatListenAddr(host, port string) string {
	h := strings.TrimSpace(host)
	if strings.HasPrefix(h, "[") && strings.HasSuffix(h, "]") {
		h = h[1 : len(h)-1]
	}
	return net.JoinHostPort(h, strings.TrimSpace(port))
}

func formatLogURL(listenAddr string) string {
	if strings.HasPrefix(listenAddr, ":") {
		return "http://localhost" + listenAddr
	}
	return "http://" + listenAddr
}
