package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"meta-hashtag-views/internal/facebook"
	"meta-hashtag-views/internal/fbengine"
)

func FacebookConfigPath(projectRoot string) string {
	return filepath.Join(projectRoot, "config", "facebook.json")
}

// FacebookSessionPath is where the newest Facebook cookie is kept, next to the database.
func FacebookSessionPath(databasePath string) string {
	return filepath.Join(filepath.Dir(databasePath), "facebook-session")
}

type Facebook struct {
	Web          facebook.WebConfig
	Cookie       facebook.SessionCookie
	CopiedCookie facebook.SessionCookie
	Limits       fbengine.Limits
	Unlimited    bool
}

type facebookQueryFile struct {
	DocID         string             `json:"doc_id"`
	FriendlyName  string             `json:"friendly_name"`
	SectionSuffix string             `json:"section_suffix,omitempty"`
	Variables     json.RawMessage    `json:"variables"`
	NextPage      *facebookQueryFile `json:"next_page,omitempty"`
}

func (q facebookQueryFile) query() facebook.GraphQLQuery {
	out := facebook.GraphQLQuery{DocID: q.DocID, FriendlyName: q.FriendlyName, Variables: q.Variables}
	if q.NextPage != nil {
		next := q.NextPage.query()
		out.NextPage = &next
	}
	return out
}

type facebookFile struct {
	BaseURL     string `json:"base_url"`
	GraphQLPath string `json:"graphql_path"`
	Page        struct {
		Path    string            `json:"path"`
		Headers map[string]string `json:"headers"`
	} `json:"page"`
	UserAgent          string            `json:"user_agent"`
	Headers            map[string]string `json:"headers"`
	Form               map[string]string `json:"form"`
	CountLabelLanguage string            `json:"count_label_language"`
	Search             facebookQueryFile `json:"search"`
	ReelsSection       facebookQueryFile `json:"reels_section"`
	ReelsNext          facebookQueryFile `json:"reels_next"`
	Pacing             struct {
		RetryAfterSeconds int `json:"retry_after_seconds"`
		TimeoutSeconds    int `json:"timeout_seconds"`
		// Concurrency is how many owners' Reels tabs one run reads at once,
		// and how many requests one run has in flight. Each run has its own,
		// so two runs can have twice as many.
		Concurrency int `json:"concurrency"`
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

var facebookSessionHeaders = []string{"cookie", "x-fb-lsd", "authorization"}

var facebookSessionFormFields = []string{"fb_dtsg", "lsd", "jazoest", "av", "__user"}

// CountLabelLanguages are the account languages whose play_count_reduced labels can be read.
var CountLabelLanguages = []string{"en", "id"}

func LoadFacebook(path string, getenv func(string) string) (Facebook, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Facebook{}, fmt.Errorf("read %s: %w", path, err)
	}
	var f facebookFile
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&f); err != nil {
		return Facebook{}, fmt.Errorf("%s: %w", path, err)
	}
	if problems := f.problems(); len(problems) > 0 {
		return Facebook{}, fmt.Errorf("%s is not ready:\n  - %s", path, strings.Join(problems, "\n  - "))
	}

	rawCookie := strings.TrimSpace(getenv("FB_SESSION_COOKIE"))
	if rawCookie == "" {
		return Facebook{}, fmt.Errorf("set FB_SESSION_COOKIE: the whole Cookie header of the dummy Facebook account")
	}
	cookie, err := facebook.NewSessionCookie(rawCookie)
	if err != nil {
		return Facebook{}, err
	}

	maxRequestsPerDay := f.Limits.MaxRequestsPerDay
	if raw := strings.TrimSpace(getenv("FB_MAX_REQUESTS_PER_DAY")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 {
			return Facebook{}, fmt.Errorf("FB_MAX_REQUESTS_PER_DAY must be a positive integer, got %q", raw)
		}
		maxRequestsPerDay = n
	}

	unlimited := f.Limits.Unlimited
	if raw := strings.TrimSpace(getenv("FB_UNLIMITED")); raw != "" {
		b, err := strconv.ParseBool(raw)
		if err != nil {
			return Facebook{}, fmt.Errorf("FB_UNLIMITED must be true or false, got %q", raw)
		}
		unlimited = b
	}

	concurrency := f.Pacing.Concurrency
	if raw := strings.TrimSpace(getenv("FB_CONCURRENCY")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > MaxConcurrency {
			return Facebook{}, fmt.Errorf("FB_CONCURRENCY must be a whole number from 1 to %d, got %q", MaxConcurrency, raw)
		}
		concurrency = n
	}

	seconds := func(n int) time.Duration { return time.Duration(n) * time.Second }
	return Facebook{
		Web: facebook.WebConfig{
			BaseURL:            strings.TrimRight(f.BaseURL, "/"),
			GraphQLPath:        f.GraphQLPath,
			PagePath:           f.Page.Path,
			PageHeaders:        f.Page.Headers,
			UserAgent:          f.UserAgent,
			Headers:            f.Headers,
			Form:               f.Form,
			CountLabelLanguage: f.CountLabelLanguage,
			Search:             f.Search.query(),
			ReelsSection:       f.ReelsSection.query(),
			SectionSuffix:      f.ReelsSection.SectionSuffix,
			ReelsNext:          f.ReelsNext.query(),
			RetryAfter:         seconds(f.Pacing.RetryAfterSeconds),
			Timeout:            seconds(f.Pacing.TimeoutSeconds),
			Concurrency:        concurrency,
			MaxRequestsPerRun:  f.Limits.MaxRequestsPerRun,
			MaxRequestsPerDay:  maxRequestsPerDay,
		},
		Cookie:       cookie,
		CopiedCookie: cookie,
		Limits: fbengine.Limits{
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

// UseSavedSession swaps in the saved session when it grew from the cookie now in .env.
func (fb *Facebook) UseSavedSession(path string) (bool, error) {
	saved, found, err := facebook.ReadSessionFile(path, fb.CopiedCookie)
	if err != nil || !found {
		return false, err
	}
	fb.Cookie = saved
	return true, nil
}

func (fb *Facebook) SaveSession(path string, session facebook.SessionCookie) error {
	return facebook.WriteSessionFile(path, session, fb.CopiedCookie)
}

func (f facebookFile) problems() []string {
	var p []string
	add := func(format string, args ...any) { p = append(p, fmt.Sprintf(format, args...)) }

	if u, err := url.Parse(f.BaseURL); err != nil || u.Scheme != "https" || u.Host == "" {
		add("base_url must be an https URL")
	}
	if !strings.HasPrefix(f.GraphQLPath, "/") {
		add("graphql_path must start with /")
	}
	if !strings.HasPrefix(f.Page.Path, "/") {
		add("page.path must start with /: the facebook.com page each run opens for fb_dtsg and lsd")
	}
	if f.UserAgent == "" {
		add("user_agent is empty: copy User-Agent from the request headers in DevTools")
	}
	known := false
	for _, lang := range CountLabelLanguages {
		known = known || f.CountLabelLanguage == lang
	}
	if !known {
		add("count_label_language must be one of %s: the language of the dummy account", strings.Join(CountLabelLanguages, ", "))
	}
	for field, headers := range map[string]map[string]string{"headers": f.Headers, "page.headers": f.Page.Headers} {
		for name := range headers {
			for _, banned := range facebookSessionHeaders {
				if strings.EqualFold(name, banned) {
					add("%s must not contain %s: the session comes only from FB_SESSION_COOKIE", field, name)
				}
			}
		}
	}
	for name := range f.Form {
		for _, banned := range facebookSessionFormFields {
			if strings.EqualFold(name, banned) {
				add("form must not contain %s: it belongs to one browser session", name)
			}
		}
		for _, own := range queryFormFields {
			if strings.EqualFold(name, own) {
				add("form must not contain %s: it comes from the queries", name)
			}
		}
	}

	check := func(name string, q facebookQueryFile, placeholders ...string) {
		if q.DocID == "" {
			add("%s.doc_id is empty: copy doc_id from the request payload in DevTools", name)
		}
		if q.FriendlyName == "" {
			add("%s.friendly_name is empty: copy fb_api_req_friendly_name from the request payload in DevTools", name)
		}
		if len(q.Variables) == 0 || !json.Valid(q.Variables) {
			add("%s.variables is missing or not valid JSON", name)
			return
		}
		for _, ph := range placeholders {
			if !bytes.Contains(q.Variables, []byte(ph)) {
				add("%s.variables must contain %s in place of the request's own value", name, ph)
			}
		}
	}
	check("search", f.Search, "{{tag}}", "{{bsid}}")
	if f.Search.NextPage == nil {
		add("search.next_page is missing: the query Facebook sends when the results are scrolled")
	} else {
		if f.Search.NextPage.NextPage != nil {
			add("search.next_page must not have its own next_page")
		}
		check("search.next_page", *f.Search.NextPage, "{{tag}}", "{{bsid}}", "{{cursor}}")
	}
	check("reels_section", f.ReelsSection, "{{owner_id}}", "{{section_token}}")
	if f.ReelsSection.SectionSuffix == "" || strings.Trim(f.ReelsSection.SectionSuffix, "0123456789") != "" {
		add("reels_section.section_suffix must be the number after the owner ID in a decoded sectionToken")
	}
	check("reels_next", f.ReelsNext, "{{collection_id}}", "{{cursor}}")

	if f.Pacing.RetryAfterSeconds < 1 || f.Pacing.TimeoutSeconds < 1 {
		add("pacing: retry_after_seconds and timeout_seconds must be at least 1")
	}
	if f.Pacing.Concurrency < 1 || f.Pacing.Concurrency > MaxConcurrency {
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
