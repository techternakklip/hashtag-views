package instagram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"meta-hashtag-views/internal/igdomain"
)

type SessionCookie struct {
	value *string
}

func NewSessionCookie(raw string) (SessionCookie, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return SessionCookie{}, errors.New("IG_SESSION_COOKIE is empty")
	}
	if cookieValue(raw, "sessionid") == "" || cookieValue(raw, "csrftoken") == "" {
		return SessionCookie{}, errors.New("IG_SESSION_COOKIE must carry sessionid and csrftoken (copy the whole Cookie header of the dummy account)")
	}
	if id := cookieValue(raw, "ds_user_id"); id == "" || strings.Trim(id, "0123456789") != "" {
		return SessionCookie{}, errors.New("IG_SESSION_COOKIE must carry ds_user_id (copy the whole Cookie header of the dummy account)")
	}
	return SessionCookie{value: &raw}, nil
}

func (c SessionCookie) String() string               { return "[redacted]" }
func (c SessionCookie) GoString() string             { return "[redacted]" }
func (c SessionCookie) LogValue() slog.Value         { return slog.StringValue("[redacted]") }
func (c SessionCookie) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
func (c SessionCookie) MarshalText() ([]byte, error) { return []byte("[redacted]"), nil }

func (c SessionCookie) raw() string {
	if c.value == nil {
		return ""
	}
	return *c.value
}

type PageTokens struct {
	value *pageTokens
}

type pageTokens struct {
	fbDtsg string
	lsd    string
	av     string
}

func NewPageTokens(fbDtsg, lsd, av string) (PageTokens, error) {
	fbDtsg, lsd, av = unescapeToken(fbDtsg), unescapeToken(lsd), strings.TrimSpace(av)
	if fbDtsg == "" || strings.ContainsAny(fbDtsg, " \t\r\n") {
		return PageTokens{}, errors.New("fb_dtsg is empty or malformed")
	}
	if lsd == "" || strings.ContainsAny(lsd, " \t\r\n") {
		return PageTokens{}, errors.New("lsd is empty or malformed")
	}
	if av == "" || strings.Trim(av, "0123456789") != "" {
		return PageTokens{}, errors.New("av is empty or not a number")
	}
	return PageTokens{value: &pageTokens{fbDtsg: fbDtsg, lsd: lsd, av: av}}, nil
}

func unescapeToken(raw string) string {
	raw = strings.TrimSpace(raw)
	if decoded, err := url.QueryUnescape(raw); err == nil {
		return decoded
	}
	return raw
}

func (t PageTokens) String() string               { return "[redacted]" }
func (t PageTokens) GoString() string             { return "[redacted]" }
func (t PageTokens) LogValue() slog.Value         { return slog.StringValue("[redacted]") }
func (t PageTokens) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
func (t PageTokens) MarshalText() ([]byte, error) { return []byte("[redacted]"), nil }

func (t PageTokens) tokens() pageTokens {
	if t.value == nil {
		return pageTokens{}
	}
	return *t.value
}

func jazoest(fbDtsg string) string {
	sum := 0
	for _, r := range fbDtsg {
		sum += int(r)
	}
	return "2" + strconv.Itoa(sum)
}

func cookieValue(raw, name string) string {
	cookies, err := http.ParseCookie(raw)
	if err != nil {
		return ""
	}
	return cookieIn(cookies, name)
}

func cookieIn(cookies []*http.Cookie, name string) string {
	for _, c := range cookies {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

func cookieHeader(cookies []*http.Cookie) string {
	parts := make([]string, 0, len(cookies))
	for _, c := range cookies {
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}

func mergeCookies(cookies, set []*http.Cookie, now time.Time) []*http.Cookie {
	out := append([]*http.Cookie(nil), cookies...)
	for _, s := range set {
		out = withoutCookies(out, s.Name)
		gone := s.Value == "" || s.MaxAge < 0 || (!s.Expires.IsZero() && s.Expires.Before(now))
		if !gone {
			out = append(out, &http.Cookie{Name: s.Name, Value: s.Value})
		}
	}
	return out
}

func withoutCookies(cookies []*http.Cookie, names ...string) []*http.Cookie {
	var out []*http.Cookie
	for _, c := range cookies {
		drop := false
		for _, name := range names {
			drop = drop || c.Name == name
		}
		if !drop {
			out = append(out, c)
		}
	}
	return out
}

type GraphQLQuery struct {
	DocID        string
	FriendlyName string
	Variables    json.RawMessage
	NextPage     *GraphQLQuery
}

func (q GraphQLQuery) forCursor(cursor string) GraphQLQuery {
	if cursor != "" && q.NextPage != nil {
		return *q.NextPage
	}
	return q
}

type WebConfig struct {
	BaseURL        string
	GraphQLPath    string
	PostDetailPath string
	PagePath       string
	LoginPagePath  string
	LoginPath      string
	UserAgent      string
	AppID          string
	Headers        map[string]string
	PageHeaders    map[string]string
	Form           map[string]string

	Search       GraphQLQuery
	ProfileReels GraphQLQuery

	RetryAfter  time.Duration
	Timeout     time.Duration
	Concurrency int

	MaxRequestsPerRun int
	MaxRequestsPerDay int
}

type Outcome string

const (
	OutcomeOK             Outcome = "ok"
	OutcomeSessionExpired Outcome = "session_expired"
	OutcomeNotFound       Outcome = "not_found"
	OutcomePrivate        Outcome = "private"
	OutcomeBlocked        Outcome = "blocked"
	OutcomeServerError    Outcome = "server_error"
	OutcomeNetworkError   Outcome = "network_error"
	OutcomeCancelled      Outcome = "cancelled"
	OutcomeOurError       Outcome = "error"
)

type RequestRecord struct {
	Endpoint  Endpoint
	Status    int
	Outcome   Outcome
	Detail    string
	MetaError int
	Duration  time.Duration
	At        time.Time
}

type RequestLog interface {
	CountSince(ctx context.Context, since time.Time) (int, error)
	Record(ctx context.Context, r RequestRecord) error
}

const maxResponseBytes = 16 << 20

type WebClient struct {
	cfg     WebConfig
	session []*http.Cookie
	creds   Credentials
	log     RequestLog
	http    *http.Client

	onSignedIn       func(SessionCookie)
	onSessionChanged func(SessionCookie)

	now   func() time.Time
	sleep func(context.Context, time.Duration) error

	signInMu   sync.Mutex
	sessionGen atomic.Int64

	mu       sync.Mutex
	inFlight int

	hookMu       sync.Mutex
	unrecognized func(endpoint Endpoint, status int, body []byte)
	every        func(endpoint Endpoint, status int, body []byte)
}

func (c *WebClient) KeepEveryAnswer(fn func(endpoint Endpoint, status int, body []byte)) {
	c.every = fn
}

func (c *WebClient) KeepUnrecognized(fn func(endpoint Endpoint, status int, body []byte)) {
	c.unrecognized = fn
}

func NewWebClient(cfg WebConfig, cookie SessionCookie, log RequestLog) *WebClient {
	session, _ := http.ParseCookie(cookie.raw())
	return &WebClient{
		cfg:     cfg,
		session: session,
		log:     log,
		http: &http.Client{
			Timeout:       cfg.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now:   time.Now,
		sleep: sleepContext,
	}
}

func (p *WebProvider) takeSlot(ctx context.Context) error {
	select {
	case p.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (p *WebProvider) freeSlot() {
	<-p.slots
}

func (c *WebClient) finished() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inFlight--
}

func (c *WebClient) cookie(name string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cookieIn(c.session, name)
}

func (c *WebClient) mergeSession(set []*http.Cookie) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.session = mergeCookies(c.session, set, c.now())
}

func (c *WebClient) dropSession(names ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.session = withoutCookies(c.session, names...)
}

func (c *WebClient) currentSession() (SessionCookie, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return NewSessionCookie(cookieHeader(c.session))
}

func (c *WebClient) sessionHeaders() (cookie, csrf string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cookieHeader(c.session), cookieIn(c.session, "csrftoken")
}

func (c *WebClient) hand(fn func(endpoint Endpoint, status int, body []byte), endpoint Endpoint, status int, body []byte) {
	if fn == nil {
		return
	}
	c.hookMu.Lock()
	defer c.hookMu.Unlock()
	fn(endpoint, status, body)
}

func (c *WebClient) SignInWith(creds Credentials, onSignedIn func(SessionCookie)) {
	c.creds = creds
	c.onSignedIn = onSignedIn
}

func (c *WebClient) KeepSessionWith(onSessionChanged func(SessionCookie)) {
	c.onSessionChanged = onSessionChanged
}

func (c *WebClient) keepNewerCookies(set []*http.Cookie) {
	if len(set) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	merged := mergeCookies(c.session, set, c.now())
	if sameCookies(merged, c.session) {
		return
	}
	session, err := NewSessionCookie(cookieHeader(merged))
	if err != nil {
		return
	}
	c.session = merged
	if c.onSessionChanged != nil {
		c.onSessionChanged(session)
	}
}

func sameCookies(a, b []*http.Cookie) bool {
	if len(a) != len(b) {
		return false
	}
	for _, c := range a {
		if cookieIn(b, c.Name) != c.Value {
			return false
		}
	}
	return true
}

func (c *WebClient) hasSession() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cookieIn(c.session, "sessionid") != "" && cookieIn(c.session, "ds_user_id") != ""
}

func (c *WebClient) NewRun() *WebProvider { return c.newProvider(false) }

func (c *WebClient) NewUnlimitedRun() *WebProvider { return c.newProvider(true) }

func (c *WebClient) newProvider(unlimited bool) *WebProvider {
	return &WebProvider{
		client: c, unlimited: unlimited, sessionGen: c.sessionGen.Load(),
		slots: make(chan struct{}, max(1, c.cfg.Concurrency)),
	}
}

type WebProvider struct {
	client     *WebClient
	sent       int
	unlimited  bool
	signedIn   atomic.Bool
	sessionGen int64

	// slots caps this run's requests in flight (WebConfig.Concurrency). Each
	// run has its own, so runs side by side never slow each other down.
	slots chan struct{}

	sessionMu sync.Mutex
	tokens    PageTokens
	tokensGen int
}

func (p *WebProvider) CheckSession(ctx context.Context) error {
	_, _, err := p.currentTokens(ctx)
	return err
}

func (p *WebProvider) currentTokens(ctx context.Context) (PageTokens, int, error) {
	p.sessionMu.Lock()
	defer p.sessionMu.Unlock()
	if p.tokens.value != nil {
		return p.tokens, p.tokensGen, nil
	}
	if err := p.loadTokens(ctx); err != nil {
		return PageTokens{}, 0, err
	}
	return p.tokens, p.tokensGen, nil
}

func (p *WebProvider) loadTokens(ctx context.Context) error {
	if !p.client.hasSession() && p.canSignIn() {
		if err := p.signIn(ctx); err != nil {
			return err
		}
	}
	tokens, err := p.readPageTokens(ctx)
	if p.mustSignIn(err) {
		if err := p.signIn(ctx); err != nil {
			return err
		}
		tokens, err = p.readPageTokens(ctx)
	}
	if err != nil {
		return err
	}
	p.tokens = tokens
	p.tokensGen++
	return nil
}

func (p *WebProvider) renewTokens(ctx context.Context, usedGen int) (PageTokens, bool, error) {
	p.sessionMu.Lock()
	defer p.sessionMu.Unlock()
	if p.tokensGen != usedGen && p.tokens.value != nil {
		return p.tokens, true, nil
	}
	if !p.canSignIn() {
		return PageTokens{}, false, nil
	}
	if err := p.signIn(ctx); err != nil {
		return PageTokens{}, true, err
	}
	if err := p.loadTokens(ctx); err != nil {
		return PageTokens{}, true, err
	}
	return p.tokens, true, nil
}

func (p *WebProvider) readPageTokens(ctx context.Context) (PageTokens, error) {
	build := func(ctx context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, p.client.cfg.BaseURL+p.client.cfg.PagePath, nil)
	}
	return fetch(ctx, p, EndpointPage, build, func(body []byte) (PageTokens, error) {
		return parsePageTokens(body, p.client.cookie("ds_user_id"))
	})
}

func (p *WebProvider) canSignIn() bool {
	return p.client.creds.Set() && !p.signedIn.Load()
}

func loginRequired(err error) bool {
	blocked, ok := errors.AsType[*BlockedError](err)
	return ok && blocked.Reason == igdomain.StopLoginRequired
}

func (p *WebProvider) mustSignIn(err error) bool {
	return loginRequired(err) && p.canSignIn()
}

func withSession[T any](ctx context.Context, p *WebProvider, call func(context.Context, PageTokens) (T, error)) (T, error) {
	var zero T
	tokens, gen, err := p.currentTokens(ctx)
	if err != nil {
		return zero, err
	}
	value, err := call(ctx, tokens)
	if !loginRequired(err) {
		return value, err
	}
	tokens, renewed, renewErr := p.renewTokens(ctx, gen)
	switch {
	case !renewed:
		return value, err
	case renewErr != nil:
		return zero, renewErr
	}
	return call(ctx, tokens)
}

func (p *WebProvider) RequestsSent() int {
	p.client.mu.Lock()
	defer p.client.mu.Unlock()
	return p.sent
}

func (p *WebProvider) SearchHashtag(ctx context.Context, tag, cursor string) (SearchPage, error) {
	return withSession(ctx, p, func(ctx context.Context, tokens PageTokens) (SearchPage, error) {
		build := func(ctx context.Context) (*http.Request, error) {
			return p.client.graphQLRequest(ctx, p.client.cfg.Search, tokens, map[string]string{"tag": tag}, cursor)
		}
		return fetch(ctx, p, EndpointSearch, build, parseSearchPage)
	})
}

func (p *WebProvider) ListProfileReels(ctx context.Context, userID, cursor string) (ProfileReelsPage, error) {
	return withSession(ctx, p, func(ctx context.Context, tokens PageTokens) (ProfileReelsPage, error) {
		build := func(ctx context.Context) (*http.Request, error) {
			return p.client.graphQLRequest(ctx, p.client.cfg.ProfileReels, tokens, map[string]string{"user_id": userID}, cursor)
		}
		return fetch(ctx, p, EndpointProfileReels, build, parseProfileReelsPage)
	})
}

func (p *WebProvider) GetPostDetail(ctx context.Context, code string) (PostDetail, error) {
	pk, err := pkFromShortcode(code)
	if err != nil {
		return PostDetail{}, err
	}
	build := func(ctx context.Context) (*http.Request, error) {
		path := strings.ReplaceAll(p.client.cfg.PostDetailPath, "{pk}", strconv.FormatUint(pk, 10))
		return http.NewRequestWithContext(ctx, http.MethodGet, p.client.cfg.BaseURL+path, nil)
	}
	return fetch(ctx, p, EndpointPostDetail, build, parsePostDetail)
}

// fetch sends a request, and once more after RetryAfter when Instagram or the
// network failed. A second failure is returned as it is: ErrServerError when
// Instagram answered 5xx, ErrUnreachable when no answer came.
func fetch[T any](ctx context.Context, p *WebProvider, endpoint Endpoint, build func(context.Context) (*http.Request, error), parse func([]byte) (T, error)) (T, error) {
	c := p.client
	value, retry, err := attempt(ctx, p, endpoint, build, parse)
	if !retry {
		return value, err
	}
	if err := c.sleep(ctx, c.cfg.RetryAfter); err != nil {
		var zero T
		return zero, err
	}
	value, _, err = attempt(ctx, p, endpoint, build, parse)
	return value, err
}

func (p *WebProvider) reserve(ctx context.Context) error {
	c := p.client
	c.mu.Lock()
	defer c.mu.Unlock()
	if !p.unlimited {
		if p.sent >= c.cfg.MaxRequestsPerRun {
			return ErrLimitReached
		}
		sentToday, err := c.log.CountSince(ctx, c.now().Add(-24*time.Hour))
		if err != nil {
			return fmt.Errorf("count today's requests: %w", err)
		}
		if sentToday+c.inFlight >= c.cfg.MaxRequestsPerDay {
			return ErrLimitReached
		}
	}
	p.sent++
	c.inFlight++
	return nil
}

func attempt[T any](ctx context.Context, p *WebProvider, endpoint Endpoint, build func(context.Context) (*http.Request, error), parse func([]byte) (T, error)) (T, bool, error) {
	var zero T
	c := p.client

	if err := p.takeSlot(ctx); err != nil {
		return zero, false, err
	}
	defer p.freeSlot()

	if err := context.Cause(ctx); err != nil {
		return zero, false, err
	}

	req, err := build(ctx)
	if err != nil {
		return zero, false, fmt.Errorf("build %s request: %w", endpoint, err)
	}
	if endpoint == EndpointPage || endpoint == EndpointLoginPage {
		c.setPageHeaders(req)
	} else {
		c.setHeaders(req)
	}

	if err := p.reserve(ctx); err != nil {
		return zero, false, err
	}
	defer c.finished()

	started := c.now()
	status, location, setCookies, body, sendErr := c.send(req)
	if endpoint == EndpointLoginPage || endpoint == EndpointLogin {
		c.mergeSession(setCookies)
	}
	if sendErr == nil {
		c.hand(c.every, endpoint, status, body)
	}
	record := RequestRecord{Endpoint: endpoint, Status: status, Duration: c.now().Sub(started), At: started}

	var retryable bool
	switch {
	case sendErr != nil && ctx.Err() != nil:
		record.Outcome = OutcomeCancelled
		sendErr = context.Cause(ctx)
	case sendErr != nil:
		record.Outcome = OutcomeNetworkError
		sendErr, retryable = ErrUnreachable, true
	case status >= 500:
		record.Outcome = OutcomeServerError
		sendErr, retryable = ErrServerError, true
	}
	if sendErr != nil {
		if logErr := c.record(ctx, record); logErr != nil {
			return zero, false, logErr
		}
		return zero, retryable, sendErr
	}

	value, err := classify(endpoint, status, location, body, parse)
	if err == nil && endpoint != EndpointLoginPage && endpoint != EndpointLogin {
		c.keepNewerCookies(setCookies)
	}
	record.Outcome, record.Detail = outcomeOf(err)
	if blocked, ok := errors.AsType[*BlockedError](err); ok {
		record.MetaError = blocked.MetaError
		if blocked.Redirect != "" {
			record.Detail += "; redirect " + blocked.Redirect
		}
		if p.mustSignIn(err) {
			record.Outcome = OutcomeSessionExpired
		}
	}
	if blocked, ok := errors.AsType[*BlockedError](err); ok && blocked.Reason == igdomain.StopUnrecognizedResponse {
		c.hand(c.unrecognized, endpoint, status, body)
	}
	if logErr := c.record(ctx, record); logErr != nil {
		return zero, false, logErr
	}
	return value, false, err
}

func (c *WebClient) send(req *http.Request) (int, string, []*http.Cookie, []byte, error) {
	resp, err := c.http.Do(req)
	if err != nil {
		if urlErr, ok := errors.AsType[*url.Error](err); ok && urlErr.Timeout() {
			return 0, "", nil, nil, errors.New("request timed out")
		}
		return 0, "", nil, nil, errors.New("request failed")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return resp.StatusCode, "", nil, nil, errors.New("reading the response failed")
	}
	return resp.StatusCode, resp.Header.Get("Location"), resp.Cookies(), body, nil
}

func (c *WebClient) record(ctx context.Context, r RequestRecord) error {
	if err := c.log.Record(context.WithoutCancel(ctx), r); err != nil {
		return fmt.Errorf("record request: %w", err)
	}
	return nil
}

func classify[T any](endpoint Endpoint, status int, location string, body []byte, parse func([]byte) (T, error)) (T, error) {
	var zero T
	switch {
	case status >= 300 && status < 400:
		switch {
		case strings.Contains(location, "/accounts/login"):
			return zero, &BlockedError{Endpoint: endpoint, Reason: igdomain.StopLoginRequired}
		case strings.Contains(location, "/challenge") || strings.Contains(location, "checkpoint"):
			return zero, &BlockedError{Endpoint: endpoint, Reason: igdomain.StopCheckpoint}
		default:
			blocked := unrecognized(endpoint)
			blocked.Redirect = redirectLabel(location)
			return zero, blocked
		}
	case status == http.StatusTooManyRequests:
		return zero, &BlockedError{Endpoint: endpoint, Reason: igdomain.StopRateLimited}
	case endpoint == EndpointLogin && status >= 200 && status < 500 && json.Valid(body):
		return parse(body)
	case status >= 200 && status < 300:
		if blocked := metaFailureIn(endpoint, body); blocked != nil {
			return zero, blocked
		}
		return parse(body)
	}

	if blocked := failureIn(endpoint, body); blocked != nil && blocked.Reason != igdomain.StopUnrecognizedResponse {
		return zero, blocked
	}
	if endpoint == EndpointPostDetail && json.Valid(body) {
		message := strings.ToLower(failureMessage(body))
		switch {
		case status == http.StatusNotFound || strings.Contains(message, "not found"):
			return zero, ErrNotFound
		case strings.Contains(message, "not authorized"):
			return zero, ErrPrivate
		}
	}
	return zero, unrecognized(endpoint)
}

var (
	redirectSegment = regexp.MustCompile(`^[A-Za-z_-]{1,40}$`)
	redirectHost    = regexp.MustCompile(`^[a-z0-9.-]{1,100}$`)
)

func redirectLabel(location string) string {
	if location == "" {
		return "without a target"
	}
	u, err := url.Parse(location)
	if err != nil {
		return "unreadable"
	}
	label := ""
	if host := strings.ToLower(u.Hostname()); host != "" && host != "www.instagram.com" && host != "instagram.com" {
		if !redirectHost.MatchString(host) {
			host = "*"
		}
		label = host
	}
	var segments []string
	for _, segment := range strings.Split(u.Path, "/") {
		if segment == "" {
			continue
		}
		if len(segments) == 2 {
			segments = append(segments, "…")
			break
		}
		if !redirectSegment.MatchString(segment) {
			segment = "*"
		}
		segments = append(segments, segment)
	}
	return label + "/" + strings.Join(segments, "/")
}

func outcomeOf(err error) (Outcome, string) {
	if blocked, ok := errors.AsType[*BlockedError](err); ok {
		return OutcomeBlocked, string(blocked.Reason)
	}
	switch {
	case err == nil:
		return OutcomeOK, ""
	case errors.Is(err, ErrNotFound):
		return OutcomeNotFound, ""
	case errors.Is(err, ErrPrivate):
		return OutcomePrivate, ""
	default:
		return OutcomeOurError, ""
	}
}

func (c *WebClient) setHeaders(req *http.Request) {
	for name, value := range c.cfg.Headers {
		if req.Header.Get(name) == "" {
			req.Header.Set(name, value)
		}
	}
	if req.Method == http.MethodGet {
		req.Header.Del("Origin")
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	req.Header.Set("X-IG-App-ID", c.cfg.AppID)
	req.Header.Set("Accept", "*/*")
	cookie, csrf := c.sessionHeaders()
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if csrf != "" {
		req.Header.Set("X-CSRFToken", csrf)
	}
}

func (c *WebClient) setPageHeaders(req *http.Request) {
	for name, value := range c.cfg.PageHeaders {
		req.Header.Set(name, value)
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	if cookie, _ := c.sessionHeaders(); cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
}

func (c *WebClient) graphQLRequest(ctx context.Context, q GraphQLQuery, pageTokens PageTokens, values map[string]string, cursor string) (*http.Request, error) {
	q = q.forCursor(cursor)
	variables, err := renderVariables(q.Variables, values, cursor)
	if err != nil {
		return nil, err
	}
	form := c.cfg.graphQLForm(q, variables)
	tokens := pageTokens.tokens()
	form.Set("fb_dtsg", tokens.fbDtsg)
	form.Set("jazoest", jazoest(tokens.fbDtsg))
	form.Set("lsd", tokens.lsd)
	form.Set("av", tokens.av)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+c.cfg.GraphQLPath, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-FB-LSD", tokens.lsd)
	if q.FriendlyName != "" {
		req.Header.Set("X-FB-Friendly-Name", q.FriendlyName)
	}
	return req, nil
}

func (c WebConfig) graphQLForm(q GraphQLQuery, variables []byte) url.Values {
	form := url.Values{}
	for name, value := range c.Form {
		form.Set(name, value)
	}
	form.Set("doc_id", q.DocID)
	form.Set("variables", string(variables))
	if q.FriendlyName != "" {
		form.Set("fb_api_req_friendly_name", q.FriendlyName)
	}
	return form
}

type RequestPreview struct {
	Name      string
	Method    string
	Path      string
	DocID     string
	Variables string
	Form      string
}

func (c WebConfig) Previews(tag, userID, code string) ([]RequestPreview, error) {
	const nextCursor = "NEXT_PAGE_CURSOR"
	var previews []RequestPreview
	if c.LoginPath != "" {
		previews = append(previews,
			RequestPreview{Name: "sign-in page, for csrftoken (only with no session or an expired one)", Method: http.MethodGet, Path: c.LoginPagePath},
			RequestPreview{Name: "sign-in as IG_USERNAME (the form is not shown: it carries the password)", Method: http.MethodPost, Path: c.LoginPath},
		)
	}
	previews = append(previews, RequestPreview{Name: "page, for fb_dtsg and lsd (once per run)", Method: http.MethodGet, Path: c.PagePath})
	graphQL := func(name string, q GraphQLQuery, values map[string]string, cursor string) error {
		q = q.forCursor(cursor)
		variables, err := renderVariables(q.Variables, values, cursor)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		previews = append(previews, RequestPreview{Name: name, Method: http.MethodPost, Path: c.GraphQLPath, DocID: q.DocID, Variables: string(variables), Form: c.graphQLForm(q, variables).Encode()})
		return nil
	}
	if err := graphQL("search, first page", c.Search, map[string]string{"tag": tag}, ""); err != nil {
		return nil, err
	}
	if err := graphQL("search, next page", c.Search, map[string]string{"tag": tag}, nextCursor); err != nil {
		return nil, err
	}
	if err := graphQL("reels tab, first page", c.ProfileReels, map[string]string{"user_id": userID}, ""); err != nil {
		return nil, err
	}
	if err := graphQL("reels tab, next page", c.ProfileReels, map[string]string{"user_id": userID}, nextCursor); err != nil {
		return nil, err
	}
	pk, err := pkFromShortcode(code)
	if err != nil {
		return nil, err
	}
	previews = append(previews, RequestPreview{
		Name: "post detail", Method: http.MethodGet,
		Path: strings.ReplaceAll(c.PostDetailPath, "{pk}", strconv.FormatUint(pk, 10)),
	})
	return previews, nil
}

func renderVariables(template json.RawMessage, values map[string]string, cursor string) ([]byte, error) {
	var tree any
	decoder := json.NewDecoder(bytes.NewReader(template))
	decoder.UseNumber()
	if err := decoder.Decode(&tree); err != nil {
		return nil, fmt.Errorf("variables template: %w", err)
	}
	var fill func(any) any
	fill = func(v any) any {
		switch v := v.(type) {
		case map[string]any:
			for k, child := range v {
				v[k] = fill(child)
			}
			return v
		case []any:
			for i, child := range v {
				v[i] = fill(child)
			}
			return v
		case string:
			if v == "{{cursor}}" {
				if cursor == "" {
					return nil
				}
				return cursor
			}
			for name, value := range values {
				v = strings.ReplaceAll(v, "{{"+name+"}}", value)
			}
			return v
		default:
			return v
		}
	}
	return json.Marshal(fill(tree))
}

func sleepContext(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-timer.C:
		return nil
	}
}
