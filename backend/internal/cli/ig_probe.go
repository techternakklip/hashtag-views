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
	"meta-hashtag-views/internal/engine"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/instagram"
	"meta-hashtag-views/internal/service"
	"meta-hashtag-views/internal/store"
)

var igWIB = time.FixedZone("WIB", 7*60*60)

var igShortcodePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

type igPrintingLog struct {
	*service.IGRequestLog
	out io.Writer
	n   int
}

func (l *igPrintingLog) Record(ctx context.Context, r instagram.RequestRecord) error {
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
	return l.IGRequestLog.Record(ctx, r)
}

func runIGProbe(cfg config.Config, repo *store.Repository, args []string, out, stderr io.Writer) error {
	flags := flag.NewFlagSet("ig-probe", flag.ContinueOnError)
	flags.SetOutput(stderr)
	tag := flags.String("tag", "", "the hashtag to count, with or without #")
	keep := flags.Bool("keep", false, "keep the body of every answer in data/probe-responses/, to see what Instagram really sends")
	check := flags.Bool("check", false, "check the config and the cookie and show the requests a probe would send, without sending any")
	detail := flags.String("detail", "", "send one post-detail request for this Reel code and print what Instagram answered")
	session := flags.Bool("session", false, "open the instagram.com page, read fb_dtsg and lsd, then send one search with them: two requests, nothing shown")
	login := flags.Bool("login", false, "sign in as IG_USERNAME, save the session, then read the page tokens with it: three requests, nothing shown")
	if err := flags.Parse(args); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	configPath := config.InstagramConfigPath(cfg.ProjectRoot)
	sessionPath := config.SessionPath(cfg.DBPath)
	dataDir := filepath.Dir(cfg.DBPath)

	if *check {
		if *tag == "" {
			*tag = "starwarsindo"
		}
		if !igdomain.ValidHashtag(*tag) {
			return errors.New("usage: make ig-probe-check [tag=<hashtag>]")
		}
		return igCheckSetup(ctx, repo, configPath, sessionPath, strings.TrimPrefix(*tag, "#"), out)
	}

	switch {
	case *login:
	case *session:
		if *tag == "" {
			*tag = "starwarsindo"
		}
		if !igdomain.ValidHashtag(*tag) {
			return errors.New("usage: make ig-probe-session [tag=<hashtag>]")
		}
	case *detail != "":
		if !igShortcodePattern.MatchString(*detail) {
			return errors.New("usage: make ig-probe-detail code=<Reel code> (the part after /reel/ in its link)")
		}
	case !igdomain.ValidHashtag(*tag):
		return errors.New("usage: make ig-probe tag=<hashtag> (letters, digits and _ only, up to 100)")
	}
	hashtag := strings.TrimPrefix(*tag, "#")

	ig, err := config.LoadInstagram(configPath, os.Getenv)
	if err != nil {
		return err
	}
	if _, err := ig.UseSavedSession(sessionPath); err != nil {
		return err
	}
	if *login && !ig.Credentials.Set() {
		return errors.New("make ig-probe-login needs IG_USERNAME and IG_PASSWORD of the dummy account in .env")
	}

	log := &igPrintingLog{IGRequestLog: service.NewIGRequestLog(repo), out: out}
	client := instagram.NewWebClient(ig.Web, ig.Cookie, log)
	client.KeepSessionWith(func(session instagram.SessionCookie) {
		if err := ig.SaveSession(sessionPath, session); err != nil {
			fmt.Fprintf(out, "  Instagram sent a newer session, but it could not be saved: %v\n", err)
			return
		}
		fmt.Fprintf(out, "  Instagram sent a newer session; saved in %s (never shown)\n", sessionPath)
	})
	if ig.Credentials.Set() {
		client.SignInWith(ig.Credentials, func(session instagram.SessionCookie) {
			if err := ig.SaveSession(sessionPath, session); err != nil {
				fmt.Fprintf(out, "  signed in, but the session could not be saved: %v\n", err)
				return
			}
			fmt.Fprintf(out, "  signed in as the dummy account; session saved in %s (never shown)\n", sessionPath)
		})
	}
	client.KeepUnrecognized(func(endpoint instagram.Endpoint, status int, body []byte) {
		path := filepath.Join(dataDir, "probe-unrecognized-"+string(endpoint)+".txt")
		if err := os.WriteFile(path, body, 0o600); err != nil {
			fmt.Fprintf(out, "  could not keep the unrecognized answer: %v\n", err)
			return
		}
		fmt.Fprintf(out, "  the answer (status %d, %d bytes, body only) is in %s\n", status, len(body), path)
	})
	if *keep {
		dir := filepath.Join(dataDir, "probe-responses")
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
		kept := 0
		client.KeepEveryAnswer(func(endpoint instagram.Endpoint, status int, body []byte) {
			kept++
			path := filepath.Join(dir, fmt.Sprintf("%02d-%s-%d.txt", kept, endpoint, status))
			if err := os.WriteFile(path, body, 0o600); err != nil {
				fmt.Fprintf(out, "  could not keep answer %d: %v\n", kept, err)
			}
		})
		fmt.Fprintf(out, "Keeping the body of every answer (only the body) in %s\n", dir)
	}
	provider := client.NewRun()
	limits := ig.Limits
	if ig.Unlimited {
		provider = client.NewUnlimitedRun()
		limits = ig.Limits.Unlimited()
	}

	if *login {
		fmt.Fprintf(out, "Sign-in: %s, then %s as IG_USERNAME, then %s for the page tokens. Three requests.\n", ig.Web.LoginPagePath, ig.Web.LoginPath, ig.Web.PagePath)
		err := provider.SignIn(ctx)
		if err == nil {
			err = provider.CheckSession(ctx)
		}
		if blocked, ok := errors.AsType[*instagram.BlockedError](err); ok {
			return fmt.Errorf("the sign-in did not work: Instagram answered %s on %s. %s", blocked.Reason, blocked.Endpoint, igSignInAdvice(blocked.Reason))
		} else if err != nil {
			return err
		}
		fmt.Fprintln(out, "Signed in: the page gave its tokens (not shown) to the new session. Runs use it from now on.")
		return nil
	}

	if *session {
		fmt.Fprintf(out, "Session: %s for fb_dtsg and lsd, then one search for #%s with them. Two requests (more if the app has to sign in).\n", ig.Web.PagePath, hashtag)
		err := provider.CheckSession(ctx)
		var page instagram.SearchPage
		if err == nil {
			page, err = provider.SearchHashtag(ctx, hashtag, "")
		}
		if blocked, ok := errors.AsType[*instagram.BlockedError](err); ok {
			return fmt.Errorf("the session does not work: Instagram answered %s on %s. %s", blocked.Reason, blocked.Endpoint, igSignInAdvice(blocked.Reason))
		} else if err != nil {
			return err
		}
		fmt.Fprintf(out, "Session works: tokens read from the page (not shown), and search accepted them with %d posts.\n", len(page.Items))
		return nil
	}

	if *detail != "" {
		fmt.Fprintf(out, "Post detail for %s: one request.\n", *detail)
		post, err := provider.GetPostDetail(ctx, *detail)
		return igPrintPostDetail(out, *detail, post, err)
	}

	if ig.Unlimited {
		fmt.Fprintf(out, "Probe #%s: unlimited (IG_UNLIMITED=true; search stops after %d empty pages in a row, a Reels tab after %d pages in a row without a target).\n",
			hashtag, limits.StopSearchAfterEmptyPages, limits.StopProfileAfterEmptyPages)
	} else {
		fmt.Fprintf(out, "Probe #%s: up to %d search pages, %d owners, %d Reels-tab pages per owner, %d requests.\n",
			hashtag, limits.MaxSearchPages, limits.MaxOwnersPerRun, limits.MaxProfilePages, ig.Web.MaxRequestsPerRun)
	}
	fmt.Fprintf(out, "No pause between requests, concurrency %d (IG_CONCURRENCY). Ctrl+C stops it.\n\n", ig.Web.Concurrency)

	result, runErr := engine.Run(ctx, provider, hashtag, limits)
	igPrintResult(out, result, provider.RequestsSent())

	switch {
	case runErr != nil:
		return fmt.Errorf("the run ended on an error of ours, nothing above is a total: %w", runErr)
	case result.StopReason.IsBlock():
		return fmt.Errorf("stopped: Instagram answered %s. %s", result.StopReason, igSignInAdvice(result.StopReason))
	case result.StopReason == igdomain.StopServerError:
		return fmt.Errorf("stopped: Instagram answered HTTP 5xx twice in a row. The network is fine; open Instagram as the dummy account in a browser: if it loads, copy a fresh Cookie header into IG_SESSION_COOKIE, otherwise Instagram is down, try later")
	case result.Stopped():
		return fmt.Errorf("stopped: %s", result.StopReason)
	}
	return nil
}

func igSignInAdvice(reason igdomain.StopReason) string {
	switch reason {
	case igdomain.StopLoginFailed:
		return "Check IG_USERNAME and IG_PASSWORD in .env"
	case igdomain.StopTwoFactorRequired:
		return "The dummy account asks for a two-factor code, which the app does not enter"
	case igdomain.StopCheckpoint:
		return "Sign in to the dummy account in a browser and finish Instagram's check (\"this was me\")"
	case igdomain.StopLoginRequired:
		return "Set IG_USERNAME and IG_PASSWORD in .env so the app can sign in, or copy a fresh Cookie header into IG_SESSION_COOKIE"
	default:
		return "Check the dummy account in a browser before the next run"
	}
}

func igCheckSetup(ctx context.Context, repo *store.Repository, configPath, sessionPath, hashtag string, out io.Writer) error {
	ig, err := config.LoadInstagram(configPath, os.Getenv)
	if err != nil {
		return err
	}
	saved, err := ig.UseSavedSession(sessionPath)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "Config: %s is complete.\n", configPath)
	switch {
	case saved:
		fmt.Fprintf(out, "Session: the one saved last in %s, from the sign-in or kept fresh from Instagram's answers; used until IG_SESSION_COOKIE changes (whether Instagram still accepts it: make ig-probe-session).\n", sessionPath)
	case strings.TrimSpace(os.Getenv("IG_SESSION_COOKIE")) != "":
		fmt.Fprintln(out, "Session: IG_SESSION_COOKIE, copied by hand (whether Instagram still accepts it: make ig-probe-session).")
	default:
		fmt.Fprintln(out, "Session: none yet; the first run signs in (or now: make ig-probe-login).")
	}
	if ig.Credentials.Set() {
		fmt.Fprintln(out, "Sign-in: IG_USERNAME and IG_PASSWORD are set; a run with no session or an expired one signs in, once.")
	} else {
		fmt.Fprintln(out, "Sign-in: off (IG_USERNAME and IG_PASSWORD are empty); an expired cookie stops the run.")
	}
	fmt.Fprintf(out, "Page tokens: each run reads fb_dtsg and lsd from %s first; av is ds_user_id from the cookie.\n", ig.Web.PagePath)

	sent, err := service.NewIGRequestLog(repo).CountSince(ctx, time.Now().Add(-24*time.Hour))
	if err != nil {
		return err
	}
	pacingDesc := fmt.Sprintf("no pause between requests, concurrency %d", ig.Web.Concurrency)
	if ig.Unlimited {
		fmt.Fprintf(out, "Requests in the last 24 hours: %d (IG_UNLIMITED=true, no daily cap).\n", sent)
		fmt.Fprintf(out, "Budget: %s, unlimited (search stops after %d empty pages in a row, a Reels tab after %d pages in a row without a target).\n\n",
			pacingDesc, ig.Limits.StopSearchAfterEmptyPages, ig.Limits.StopProfileAfterEmptyPages)
	} else {
		fmt.Fprintf(out, "Requests in the last 24 hours: %d of %d.\n", sent, ig.Web.MaxRequestsPerDay)
		fmt.Fprintf(out, "Budget: %s, %d per run, %d search pages, %d owners, %d Reels-tab pages per owner.\n\n",
			pacingDesc, ig.Web.MaxRequestsPerRun, ig.Limits.MaxSearchPages, ig.Limits.MaxOwnersPerRun, ig.Limits.MaxProfilePages)
	}

	previews, err := ig.Web.Previews(hashtag, "1945400178", "DgYIAlyBaZ5")
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "The requests a probe of #%s would send (the sign-in only when needed; an example owner and Reel for the last three):\n", hashtag)
	for _, p := range previews {
		fmt.Fprintf(out, "\n  %s\n    %s %s%s\n", p.Name, p.Method, ig.Web.BaseURL, p.Path)
		if p.DocID != "" {
			fmt.Fprintf(out, "    doc_id    %s\n    variables %s\n    form      %s\n", p.DocID, p.Variables, p.Form)
		}
	}
	fmt.Fprintln(out, "\nNo request was sent.")
	return nil
}

func igPrintPostDetail(out io.Writer, code string, post instagram.PostDetail, err error) error {
	fmt.Fprintln(out)
	var blocked *instagram.BlockedError
	switch {
	case errors.Is(err, instagram.ErrNotFound):
		fmt.Fprintf(out, "%s: not_found. Instagram answered in JSON that this Reel does not exist.\n", code)
		return nil
	case errors.Is(err, instagram.ErrPrivate):
		fmt.Fprintf(out, "%s: private. The owner's account is private; it is not read.\n", code)
		return nil
	case errors.As(err, &blocked):
		return fmt.Errorf("stopped: Instagram answered %s. Check the dummy account in a browser before the next run", blocked.Reason)
	case err != nil:
		return fmt.Errorf("the request did not complete: %w", err)
	}

	views := "hidden (play_count is null)"
	if post.PlayCount != nil {
		views = fmt.Sprint(*post.PlayCount)
	}
	tags := "-"
	if found := igdomain.ExtractHashtags(post.Caption); len(found) > 0 {
		tags = "#" + strings.Join(found, " #")
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintf(w, "Code\t%s\n", post.Code)
	fmt.Fprintf(w, "Owner\t@%s\n", post.Owner.Username)
	fmt.Fprintf(w, "Media type\t%d\n", post.MediaType)
	fmt.Fprintf(w, "Posted (WIB)\t%s\n", time.Unix(post.TakenAt, 0).In(igWIB).Format("2006-01-02 15:04"))
	fmt.Fprintf(w, "Views\t%s\n", views)
	fmt.Fprintf(w, "Hashtags\t%s\n", tags)
	fmt.Fprintf(w, "Link\thttps://www.instagram.com/reel/%s/\n", code)
	return w.Flush()
}

func igPrintResult(out io.Writer, result engine.Result, requests int) {
	fmt.Fprintln(out)
	if len(result.Reels) > 0 {
		w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "CODE\tOWNER\tVIEWS\tSTATUS\tPOSTED (WIB)\tLINK")
		for _, r := range result.Reels {
			views := "-"
			if r.PlayCount != nil {
				views = fmt.Sprint(*r.PlayCount)
			}
			status := string(r.Status)
			if status == "" {
				status = "not checked"
			}
			fmt.Fprintf(w, "%s\t@%s\t%s\t%s\t%s\thttps://www.instagram.com/reel/%s/\n",
				r.Code, r.Owner.Username, views, status, time.Unix(r.TakenAt, 0).In(igWIB).Format("2006-01-02"), r.Code)
		}
		w.Flush()
		fmt.Fprintln(out)
	}

	summary := engine.Summarize(result.Reels)
	label := "Total views"
	if result.Stopped() {
		label = "Partial views (the run stopped, this is not a total)"
	}
	fmt.Fprintf(out, "%s for #%s: %d, from %d Reels (a lower bound: search shows Top posts only)\n",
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
	fmt.Fprintf(out, "Owners checked: %d. Requests sent: %d.\n", result.OwnersChecked, requests)
}
