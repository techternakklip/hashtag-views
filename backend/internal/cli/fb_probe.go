package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"meta-hashtag-views/internal/config"
	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/fbengine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

var fbOwnerIDPattern = regexp.MustCompile(`^[0-9]{1,25}$`)

type fbPrintingLog struct {
	facebook.RequestLog
	out io.Writer
	n   int
}

func (l *fbPrintingLog) Record(ctx context.Context, r facebook.RequestRecord) error {
	l.n++
	status := "-"
	if r.Status != 0 {
		status = fmt.Sprint(r.Status)
	}
	line := fmt.Sprintf("  #%-3d %s  %-13s %-4s %s", l.n, r.At.In(igWIB).Format("15:04:05"), r.Endpoint, status, r.Outcome)
	if r.Detail != "" {
		line += " (" + r.Detail + ")"
	}
	if r.MetaError != 0 {
		line += fmt.Sprintf(" meta error %d", r.MetaError)
	}
	fmt.Fprintf(l.out, "%s  %dms\n", line, r.Duration.Milliseconds())
	return l.RequestLog.Record(ctx, r)
}

func runFBProbe(cfg config.Config, repo *store.Repository, args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("fb-probe", flag.ContinueOnError)
	flags.SetOutput(stderr)
	tag := flags.String("tag", "", "the hashtag to count, with or without #")
	keep := flags.Bool("keep", false, "keep the body of every answer in data/fb-probe-responses/, to see what Facebook really sends")
	check := flags.Bool("check", false, "check the config and the cookie and show the requests a probe would send, without sending any")
	session := flags.Bool("session", false, "open the Facebook page, read fb_dtsg and lsd, then send one search with them: two requests, nothing shown")
	owner := flags.String("owner", "", "read the first Reels page of this owner ID and print its Reels and rounded counts: two requests")
	if err := flags.Parse(args); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	configPath := config.FacebookConfigPath(cfg.ProjectRoot)
	sessionPath := config.FacebookSessionPath(cfg.DBPath)
	dataDir := filepath.Dir(cfg.DBPath)

	switch {
	case *check || *session:
		if *tag == "" {
			*tag = "starwars"
		}
		if !igdomain.ValidHashtag(*tag) {
			return errors.New("usage: make fb-probe-check [tag=<hashtag>]")
		}
	case *owner != "":
		if !fbOwnerIDPattern.MatchString(*owner) {
			return errors.New("usage: make fb-probe-owner id=<numeric owner ID>")
		}
	case !igdomain.ValidHashtag(*tag):
		return errors.New("usage: make fb-probe tag=<hashtag> (letters, digits and _ only, up to 100)")
	}
	hashtag := strings.TrimPrefix(*tag, "#")

	fb, err := config.LoadFacebook(configPath, os.Getenv)
	if err != nil {
		return err
	}
	saved, err := fb.UseSavedSession(sessionPath)
	if err != nil {
		return err
	}
	if *check {
		return fbCheckSetup(ctx, repo, fb, configPath, sessionPath, saved, hashtag, out)
	}

	log := &fbPrintingLog{RequestLog: service.NewFBRequestLog(repo), out: out}
	client := facebook.NewWebClient(fb.Web, fb.Cookie, log)
	client.KeepSessionWith(func(s facebook.SessionCookie) {
		if err := fb.SaveSession(sessionPath, s); err != nil {
			fmt.Fprintf(out, "  Facebook sent a newer session, but it could not be saved: %v\n", err)
			return
		}
		fmt.Fprintf(out, "  Facebook sent a newer session; saved in %s (never shown)\n", sessionPath)
	})
	client.KeepUnrecognized(func(endpoint facebook.Endpoint, status int, body []byte) {
		path := filepath.Join(dataDir, "fb-probe-unrecognized-"+string(endpoint)+".txt")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			fmt.Fprintf(out, "  could not keep the unrecognized answer: %v\n", err)
			return
		}
		fmt.Fprintf(out, "  the answer (status %d, %d bytes, body only) is in %s\n", status, len(body), path)
	})
	if *keep {
		dir := filepath.Join(dataDir, "fb-probe-responses")
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		kept := 0
		client.KeepEveryAnswer(func(endpoint facebook.Endpoint, status int, body []byte) {
			kept++
			path := filepath.Join(dir, fmt.Sprintf("%02d-%s-%d.txt", kept, endpoint, status))
			if err := os.WriteFile(path, body, 0o600); err != nil {
				fmt.Fprintf(out, "  could not keep answer %d: %v\n", kept, err)
			}
		})
		fmt.Fprintf(out, "Keeping the body of every answer (only the body) in %s\n", dir)
	}
	provider := client.NewRun()
	limits := fb.Limits
	if fb.Unlimited {
		provider = client.NewUnlimitedRun()
		limits = fb.Limits.Unlimited()
	}

	if *session {
		fmt.Fprintf(out, "Session: %s for fb_dtsg and lsd, then one search for #%s with them. Two requests.\n", fb.Web.PagePath, hashtag)
		err := provider.CheckSession(ctx)
		var page facebook.SearchPage
		if err == nil {
			page, err = provider.SearchVideos(ctx, hashtag, "")
		}
		if blocked, ok := errors.AsType[*facebook.BlockedError](err); ok {
			return fmt.Errorf("the session does not work: Facebook answered %s on %s. %s", blocked.Reason, blocked.Endpoint, fbAdvice(blocked.Reason))
		} else if err != nil {
			return err
		}
		fmt.Fprintf(out, "Session works: tokens read from the page (not shown), and search accepted them with %d videos (host %s).\n", len(page.Items), client.BaseURL())
		return nil
	}

	if *owner != "" {
		fmt.Fprintf(out, "Reels tab of owner %s: the page for the tokens, then the first Reels page. Two requests.\n", *owner)
		page, err := provider.OwnerReels(ctx, *owner, "", "")
		if blocked, ok := errors.AsType[*facebook.BlockedError](err); ok {
			return fmt.Errorf("stopped: Facebook answered %s on %s. %s", blocked.Reason, blocked.Endpoint, fbAdvice(blocked.Reason))
		} else if err != nil {
			return err
		}
		return fbPrintReelsPage(out, page)
	}

	if fb.Unlimited {
		fmt.Fprintf(out, "Probe #%s: unlimited (FB_UNLIMITED=true; search stops after %d empty pages in a row, a Reels tab after %d pages in a row without a target).\n",
			hashtag, limits.StopSearchAfterEmptyPages, limits.StopProfileAfterEmptyPages)
	} else {
		fmt.Fprintf(out, "Probe #%s: up to %d search pages, %d owners, %d Reels-tab pages per owner, %d requests.\n",
			hashtag, limits.MaxSearchPages, limits.MaxOwnersPerRun, limits.MaxProfilePages, fb.Web.MaxRequestsPerRun)
	}
	fmt.Fprintln(out, "One request at a time, no pause between them. Ctrl+C stops it.")
	fmt.Fprintln(out)

	result, runErr := fbengine.RunWith(ctx, provider, hashtag, limits, fbengine.Options{
		Owner: func(e fbengine.OwnerEvent) {
			if e.Kind == fbengine.OwnerChecking {
				fmt.Fprintf(out, "  owner %s (%s)\n", e.Owner, e.OwnerID)
			}
		},
	})
	fbPrintResult(out, result, provider.RequestsSent())

	switch {
	case runErr != nil:
		return fmt.Errorf("the run ended on an error of ours, nothing above is a total: %w", runErr)
	case result.StopReason.IsBlock():
		return fmt.Errorf("stopped: Facebook answered %s. %s", result.StopReason, fbAdvice(result.StopReason))
	case result.StopReason == igdomain.StopServerError:
		return fmt.Errorf("stopped: Facebook answered HTTP 5xx twice in a row. The network is fine; open Facebook as the dummy account in a browser: if it loads, copy a fresh Cookie header into FB_SESSION_COOKIE, otherwise Facebook is down, try later")
	case result.Stopped():
		return fmt.Errorf("stopped: %s", result.StopReason)
	}
	return nil
}

func fbAdvice(reason igdomain.StopReason) string {
	switch reason {
	case igdomain.StopCheckpoint:
		return "Open Facebook as the dummy account in a browser and finish Facebook's check"
	case igdomain.StopLoginRequired:
		return "Sign in to the dummy account in a browser and copy a fresh Cookie header into FB_SESSION_COOKIE"
	case igdomain.StopRateLimited:
		return "Facebook is slowing the dummy account down; wait before the next run"
	case igdomain.StopUnrecognizedResponse:
		return "Facebook answered in a shape the parser does not know (a doc_id may have changed); see the kept answer"
	default:
		return "Check the dummy account in a browser before the next run"
	}
}

func fbCheckSetup(ctx context.Context, repo *store.Repository, fb config.Facebook, configPath, sessionPath string, saved bool, hashtag string, out io.Writer) error {
	fmt.Fprintf(out, "Config: %s is complete.\n", configPath)
	if saved {
		fmt.Fprintf(out, "Session: the one saved last in %s, kept fresh from Facebook's answers; used until FB_SESSION_COOKIE changes (whether Facebook still accepts it: make fb-probe-session).\n", sessionPath)
	} else {
		fmt.Fprintln(out, "Session: FB_SESSION_COOKIE, copied by hand (whether Facebook still accepts it: make fb-probe-session).")
	}
	fmt.Fprintf(out, "Page tokens: each run reads fb_dtsg and lsd from %s first; av is c_user from the cookie.\n", fb.Web.PagePath)
	fmt.Fprintf(out, "Counts: Facebook shows them rounded (\"229K\"); labels are read as %q.\n", fb.Web.CountLabelLanguage)
	sent, err := service.NewFBRequestLog(repo).CountSince(ctx, time.Now().Add(-24*time.Hour))
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Requests in the last 24 hours: %d.\n", sent)
	if fb.Unlimited {
		fmt.Fprintf(out, "Budget: one request at a time, no pause, unlimited (FB_UNLIMITED=true; search stops after %d empty pages in a row, a Reels tab after %d pages in a row without a target).\n\n",
			fb.Limits.StopSearchAfterEmptyPages, fb.Limits.StopProfileAfterEmptyPages)
	} else {
		fmt.Fprintf(out, "Budget: one request at a time, no pause, %d per run, %d a day, %d search pages, %d owners, %d Reels-tab pages per owner.\n\n",
			fb.Web.MaxRequestsPerRun, fb.Web.MaxRequestsPerDay, fb.Limits.MaxSearchPages, fb.Limits.MaxOwnersPerRun, fb.Limits.MaxProfilePages)
	}

	previews, err := fb.Web.Previews(hashtag, "100044523785847")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "The requests a probe of #%s would send (an example owner for the Reels tab):\n", hashtag)
	for _, p := range previews {
		fmt.Fprintf(out, "\n  %s\n    %s %s%s\n", p.Name, p.Method, fb.Web.BaseURL, p.Path)
		if p.DocID != "" {
			fmt.Fprintf(out, "    doc_id    %s (%s)\n    variables %s\n", p.DocID, p.FriendlyName, p.Variables)
		}
	}
	fmt.Fprintln(out, "\nNo request was sent.")
	return nil
}

func fbViews(playCount *int64, label string) string {
	switch {
	case playCount != nil:
		return fmt.Sprintf("≈%d (%s)", *playCount, label)
	case label != "":
		return "hidden (" + label + ")"
	default:
		return "-"
	}
}

func fbReelLink(videoID string) string { return "https://www.facebook.com/reel/" + videoID }

func fbPrintReelsPage(out io.Writer, page facebook.ReelsPage) error {
	fmt.Fprintln(out)
	if page.NoReelsTab {
		fmt.Fprintln(out, "This owner has no Reels tab; their Reels would be not_found.")
		return nil
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "VIDEO ID\tVIEWS\tPOSTED (WIB)\tLINK")
	for _, r := range page.Reels {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", r.VideoID, fbViews(r.PlayCount, r.Label), time.Unix(r.CreatedAt, 0).In(igWIB).Format("2006-01-02 15:04"), fbReelLink(r.VideoID))
	}
	if err := w.Flush(); err != nil {
		return err
	}
	fmt.Fprintf(out, "\n%d Reels; more pages: %v.\n", len(page.Reels), page.HasNextPage)
	return nil
}

func fbPrintResult(out io.Writer, result fbengine.Result, requests int) {
	fmt.Fprintln(out)
	if len(result.Reels) > 0 {
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "VIDEO ID\tOWNER\tVIEWS\tSTATUS\tPOSTED (WIB)\tLINK")
		for _, r := range result.Reels {
			status := string(r.Status)
			if status == "" {
				status = "not checked"
			}
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n",
				r.VideoID, r.Owner.Name, fbViews(r.PlayCount, r.Label), status, time.Unix(r.CreatedAt, 0).In(igWIB).Format("2006-01-02"), fbReelLink(r.VideoID))
		}
		w.Flush()
		fmt.Fprintln(out)
	}

	summary := fbengine.Summarize(result.Reels)
	label := "Total views"
	if result.Stopped() {
		label = "Partial views (the run stopped, this is not a total)"
	}
	fmt.Fprintf(out, "%s for #%s: ≈%d, from %d Reels (Facebook rounds each count; a lower bound: search shows what Facebook ranks)\n",
		label, result.Tag, summary.TotalViews, summary.Counted)

	var leftOut []string
	for status, n := range summary.LeftOut {
		name := string(status)
		if name == "" {
			name = "not checked"
		}
		leftOut = append(leftOut, fmt.Sprintf("%d %s", n, name))
	}
	sort.Strings(leftOut)
	if len(leftOut) > 0 {
		fmt.Fprintf(out, "Left out: %s\n", strings.Join(leftOut, ", "))
	}
	if len(result.Refreshed) > 0 {
		fmt.Fprintf(out, "Known Reels refreshed: %d\n", len(result.Refreshed))
	}
	fmt.Fprintf(out, "Owners checked: %d. Requests sent: %d.\n", result.OwnersChecked, requests)
}
