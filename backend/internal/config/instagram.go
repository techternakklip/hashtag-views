package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"meta-hashtag-views/internal/engine"
	"meta-hashtag-views/internal/instagram"
)

func InstagramConfigPath(projectRoot string) string {
	return filepath.Join(projectRoot, "config", "instagram.json")
}

type Instagram struct {
	Web          instagram.WebConfig
	Cookie       instagram.SessionCookie
	CopiedCookie instagram.SessionCookie
	Credentials  instagram.Credentials
	Limits       engine.Limits
	Unlimited    bool
}

type queryFile struct {
	DocID        string          `json:"doc_id"`
	FriendlyName string          `json:"friendly_name"`
	Variables    json.RawMessage `json:"variables"`
	NextPage     *queryFile      `json:"next_page,omitempty"`
}

func (q queryFile) query() instagram.GraphQLQuery {
	out := instagram.GraphQLQuery{DocID: q.DocID, FriendlyName: q.FriendlyName, Variables: q.Variables}
	if q.NextPage != nil {
		next := q.NextPage.query()
		out.NextPage = &next
	}
	return out
}

type instagramFile struct {
	BaseURL        string `json:"base_url"`
	GraphQLPath    string `json:"graphql_path"`
	PostDetailPath string `json:"post_detail_path"`
	Page           struct {
		Path    string            `json:"path"`
		Headers map[string]string `json:"headers"`
	} `json:"page"`
	Login struct {
		PagePath string `json:"page_path"`
		Path     string `json:"path"`
	} `json:"login"`
	UserAgent    string            `json:"user_agent"`
	AppID        string            `json:"app_id"`
	Headers      map[string]string `json:"headers"`
	Form         map[string]string `json:"form"`
	Search       queryFile         `json:"search"`
	ProfileReels queryFile         `json:"profile_reels"`
	Pacing       struct {
		Concurrency       int `json:"concurrency"`
		RetryAfterSeconds int `json:"retry_after_seconds"`
		TimeoutSeconds    int `json:"timeout_seconds"`
	} `json:"pacing"`
	Limits struct {
		Unlimited                  bool `json:"unlimited"`
		MaxSearchPages             int  `json:"max_search_pages"`
		MaxOwnersPerRun            int  `json:"max_owners_per_run"`
		MaxProfilePages            int  `json:"max_profile_pages"`
		MaxRequestsPerRun          int  `json:"max_requests_per_run"`
		MaxRequestsPerDay          int  `json:"max_requests_per_day"`
		StopSearchAfterEmptyPages  int  `json:"stop_search_after_empty_pages"`
		StopProfileAfterEmptyPages int  `json:"stop_profile_after_empty_pages"`
	} `json:"limits"`
}

const MaxConcurrency = 5

var sessionHeaders = []string{"cookie", "x-csrftoken", "authorization", "x-ig-www-claim"}

var sessionFormFields = []string{"fb_dtsg", "lsd", "jazoest", "av"}
var queryFormFields = []string{"doc_id", "variables", "fb_api_req_friendly_name"}

func LoadInstagram(path string, getenv func(string) string) (Instagram, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Instagram{}, fmt.Errorf("read %s: %w", path, err)
	}
	var f instagramFile
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&f); err != nil {
		return Instagram{}, fmt.Errorf("%s: %w", path, err)
	}
	if problems := f.problems(); len(problems) > 0 {
		return Instagram{}, fmt.Errorf("%s is not ready:\n  - %s", path, strings.Join(problems, "\n  - "))
	}

	credentials, err := instagram.NewCredentials(getenv("IG_USERNAME"), getenv("IG_PASSWORD"))
	if err != nil {
		return Instagram{}, err
	}
	var cookie instagram.SessionCookie
	switch rawCookie := strings.TrimSpace(getenv("IG_SESSION_COOKIE")); {
	case rawCookie != "":
		if cookie, err = instagram.NewSessionCookie(rawCookie); err != nil {
			return Instagram{}, err
		}
	case !credentials.Set():
		return Instagram{}, errors.New("set IG_USERNAME and IG_PASSWORD of the dummy account (or a copied IG_SESSION_COOKIE)")
	}
	if credentials.Set() && (!strings.HasPrefix(f.Login.PagePath, "/") || !strings.HasPrefix(f.Login.Path, "/")) {
		return Instagram{}, fmt.Errorf("%s: login.page_path and login.path must start with /: IG_USERNAME needs them to sign in", path)
	}

	maxRequestsPerDay := f.Limits.MaxRequestsPerDay
	if raw := strings.TrimSpace(getenv("IG_MAX_REQUESTS_PER_DAY")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return Instagram{}, fmt.Errorf("IG_MAX_REQUESTS_PER_DAY must be a positive integer, got %q", raw)
		}
		maxRequestsPerDay = n
	}

	unlimited := f.Limits.Unlimited
	if raw := strings.TrimSpace(getenv("IG_UNLIMITED")); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return Instagram{}, fmt.Errorf("IG_UNLIMITED must be true or false, got %q", raw)
		}
		unlimited = b
	}

	concurrency := f.Pacing.Concurrency
	if raw := strings.TrimSpace(getenv("IG_CONCURRENCY")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > MaxConcurrency {
			return Instagram{}, fmt.Errorf("IG_CONCURRENCY must be a whole number from 1 to %d, got %q", MaxConcurrency, raw)
		}
		concurrency = n
	}

	seconds := func(n int) time.Duration { return time.Duration(n) * time.Second }
	return Instagram{
		Web: instagram.WebConfig{
			BaseURL:           strings.TrimRight(f.BaseURL, "/"),
			GraphQLPath:       f.GraphQLPath,
			PostDetailPath:    f.PostDetailPath,
			PagePath:          f.Page.Path,
			LoginPagePath:     f.Login.PagePath,
			LoginPath:         f.Login.Path,
			PageHeaders:       f.Page.Headers,
			UserAgent:         f.UserAgent,
			AppID:             f.AppID,
			Headers:           f.Headers,
			Form:              f.Form,
			Search:            f.Search.query(),
			ProfileReels:      f.ProfileReels.query(),
			RetryAfter:        seconds(f.Pacing.RetryAfterSeconds),
			Timeout:           seconds(f.Pacing.TimeoutSeconds),
			Concurrency:       concurrency,
			MaxRequestsPerRun: f.Limits.MaxRequestsPerRun,
			MaxRequestsPerDay: maxRequestsPerDay,
		},
		Cookie:       cookie,
		CopiedCookie: cookie,
		Credentials:  credentials,
		Limits: engine.Limits{
			MaxSearchPages:             f.Limits.MaxSearchPages,
			MaxOwnersPerRun:            f.Limits.MaxOwnersPerRun,
			MaxProfilePages:            f.Limits.MaxProfilePages,
			StopSearchAfterEmptyPages:  f.Limits.StopSearchAfterEmptyPages,
			StopProfileAfterEmptyPages: f.Limits.StopProfileAfterEmptyPages,
			OwnerWorkers:               concurrency,
		},
		Unlimited: unlimited,
	}, nil
}

func SessionPath(databasePath string) string {
	return filepath.Join(filepath.Dir(databasePath), "instagram-session")
}

func (ig *Instagram) UseSavedSession(path string) (bool, error) {
	saved, found, err := instagram.ReadSessionFile(path, ig.CopiedCookie)
	if err != nil || !found {
		return false, err
	}
	ig.Cookie = saved
	return true, nil
}

func (ig *Instagram) SaveSession(path string, session instagram.SessionCookie) error {
	return instagram.WriteSessionFile(path, session, ig.CopiedCookie)
}

func (f instagramFile) problems() []string {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }

	if u, err := url.Parse(f.BaseURL); err != nil || u.Scheme != "https" || u.Host == "" {
		add("base_url must be an https URL")
	}
	if !strings.HasPrefix(f.GraphQLPath, "/") {
		add("graphql_path must start with /")
	}
	if !strings.HasPrefix(f.PostDetailPath, "/") || !strings.Contains(f.PostDetailPath, "{pk}") {
		add("post_detail_path must start with / and contain {pk}")
	}
	if !strings.HasPrefix(f.Page.Path, "/") {
		add("page.path must start with /: the instagram.com page each run opens for fb_dtsg and lsd")
	}
	if f.UserAgent == "" {
		add("user_agent is empty: copy User-Agent from the request headers in DevTools")
	}
	if f.AppID == "" {
		add("app_id is empty: copy x-ig-app-id from the request headers in DevTools")
	}
	for field, headers := range map[string]map[string]string{"headers": f.Headers, "page.headers": f.Page.Headers} {
		for name := range headers {
			for _, banned := range sessionHeaders {
				if strings.EqualFold(name, banned) {
					add("%s must not contain %s: the session comes only from the sign-in or IG_SESSION_COOKIE", field, name)
				}
			}
		}
	}
	for name := range f.Form {
		for _, banned := range sessionFormFields {
			if strings.EqualFold(name, banned) {
				add("form must not contain %s: it belongs to one browser session", name)
			}
		}
		for _, own := range queryFormFields {
			if strings.EqualFold(name, own) {
				add("form must not contain %s: it comes from search and profile_reels", name)
			}
		}
	}
	var queryProblems func(name string, q queryFile, placeholders ...string)
	queryProblems = func(name string, q queryFile, placeholders ...string) {
		if q.DocID == "" {
			add("%s.doc_id is empty: copy doc_id from the request payload in DevTools", name)
		}
		for _, ph := range placeholders {
			if !bytes.Contains(q.Variables, []byte(ph)) {
				add("%s.variables must contain %s in place of the request's own value", name, ph)
			}
		}
		if len(q.Variables) > 0 && !json.Valid(q.Variables) {
			add("%s.variables is not valid JSON", name)
		}
		if q.NextPage != nil {
			if q.NextPage.NextPage != nil {
				add("%s.next_page must not have its own next_page", name)
				return
			}
			queryProblems(name+".next_page", *q.NextPage, append(placeholders, "{{cursor}}")...)
		}
	}
	checkQuery := func(name string, q queryFile, value string) {
		if q.NextPage != nil {
			queryProblems(name, q, value)
			return
		}
		queryProblems(name, q, value, "{{cursor}}")
	}
	checkQuery("search", f.Search, "{{tag}}")
	checkQuery("profile_reels", f.ProfileReels, "{{user_id}}")

	pacing := f.Pacing
	if pacing.RetryAfterSeconds < 1 || pacing.TimeoutSeconds < 1 {
		add("pacing: retry_after_seconds and timeout_seconds must be at least 1")
	}
	if pacing.Concurrency < 1 || pacing.Concurrency > MaxConcurrency {
		add("pacing: concurrency must be from 1 to %d", MaxConcurrency)
	}
	limits := f.Limits
	if limits.MaxSearchPages < 1 || limits.MaxOwnersPerRun < 1 || limits.MaxProfilePages < 1 ||
		limits.MaxRequestsPerRun < 1 || limits.MaxRequestsPerDay < 1 || limits.StopSearchAfterEmptyPages < 1 ||
		limits.StopProfileAfterEmptyPages < 1 {
		add("limits: every limit must be at least 1")
	}
	return p
}
