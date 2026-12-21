package facebook

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"meta-hashtag-views/internal/igdomain"
)

type Outcome string

const (
	OutcomeOK            Outcome = "ok"
	OutcomeTokensExpired Outcome = "tokens_expired"
	OutcomeBlocked       Outcome = "blocked"
	OutcomeServerError   Outcome = "server_error"
	OutcomeNetworkError  Outcome = "network_error"
	OutcomeCancelled     Outcome = "cancelled"
	OutcomeOurError      Outcome = "error"
)

// RequestRecord is one request sent to Facebook, for fb_request_log. It never
// holds a URL, a header, a body or the cookie.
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

const (
	maxResponseBytes = 64 << 20
	maxRedirects     = 3
)

// WebClient talks to facebook.com as the dummy account. One client serves
// every run; each run gets its own WebProvider.
type WebClient struct {
	cfg  WebConfig
	log  RequestLog
	http *http.Client

	onSessionChanged func(SessionCookie)

	now        func() time.Time
	sleep      func(context.Context, time.Duration) error
	followHost func(host string) bool

	mu       sync.Mutex
	session  []*http.Cookie
	baseURL  string
	inFlight int

	hookMu       sync.Mutex
	unrecognized func(endpoint Endpoint, status int, body []byte)
	every        func(endpoint Endpoint, status int, body []byte)
}

func NewWebClient(cfg WebConfig, cookie SessionCookie, log RequestLog) *WebClient {
	session, _ := http.ParseCookie(cookie.raw())
	return &WebClient{
		cfg:     cfg,
		log:     log,
		session: session,
		baseURL: cfg.BaseURL,
		http: &http.Client{
			Timeout:       cfg.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now:        time.Now,
		sleep:      sleepContext,
		followHost: facebookHost,
	}
}

// KeepSessionWith is called with the session each time Facebook sends a newer cookie.
func (c *WebClient) KeepSessionWith(fn func(SessionCookie)) { c.onSessionChanged = fn }

// KeepUnrecognized is handed every answer the parsers could not read.
func (c *WebClient) KeepUnrecognized(fn func(endpoint Endpoint, status int, body []byte)) {
	c.unrecognized = fn
}

// KeepEveryAnswer is handed every answer.
func (c *WebClient) KeepEveryAnswer(fn func(endpoint Endpoint, status int, body []byte)) {
	c.every = fn
}

// BaseURL is where Facebook serves this account: www.facebook.com may send it
// to another host, such as web.facebook.com.
func (c *WebClient) BaseURL() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.baseURL
}

func (c *WebClient) setBaseURL(u *url.URL) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.baseURL = u.Scheme + "://" + u.Host
}

func (c *WebClient) cookieHeader() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return cookieHeader(c.session)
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
		// Facebook dropped c_user, xs or datr: keep the old session, so the
		// next request shows the login wall plainly.
		return
	}
	c.session = merged
	if c.onSessionChanged != nil {
		c.onSessionChanged(session)
	}
}

func (c *WebClient) hand(fn func(endpoint Endpoint, status int, body []byte), endpoint Endpoint, status int, body []byte) {
	if fn == nil {
		return
	}
	c.hookMu.Lock()
	defer c.hookMu.Unlock()
	fn(endpoint, status, body)
}

func (c *WebClient) NewRun() *WebProvider { return c.newProvider(false) }

func (c *WebClient) NewUnlimitedRun() *WebProvider { return c.newProvider(true) }

func (c *WebClient) newProvider(unlimited bool) *WebProvider {
	return &WebProvider{
		client: c, unlimited: unlimited, bsid: newUUID(), tsid: newTSID(),
		slots: make(chan struct{}, max(1, c.cfg.Concurrency)),
	}
}

// WebProvider is one run's view of Facebook: its own search session, page
// tokens, and request count.
type WebProvider struct {
	client    *WebClient
	unlimited bool
	sent      int
	bsid      string
	tsid      string

	// slots caps this run's requests in flight (WebConfig.Concurrency). Each
	// run has its own, so runs side by side never slow each other down.
	slots chan struct{}

	tokensMu  sync.Mutex
	tokens    PageTokens
	tokensGen int
}

func (p *WebProvider) RequestsSent() int {
	p.client.mu.Lock()
	defer p.client.mu.Unlock()
	return p.sent
}

// CheckSession reads the page tokens, which proves the session is signed in.
func (p *WebProvider) CheckSession(ctx context.Context) error {
	_, _, err := p.currentTokens(ctx)
	return err
}

func (p *WebProvider) currentTokens(ctx context.Context) (PageTokens, int, error) {
	p.tokensMu.Lock()
	defer p.tokensMu.Unlock()
	if p.tokens.value == nil {
		if err := p.loadTokens(ctx); err != nil {
			return PageTokens{}, 0, err
		}
	}
	return p.tokens, p.tokensGen, nil
}

func (p *WebProvider) loadTokens(ctx context.Context) error {
	build := func(ctx context.Context) (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.client.BaseURL()+p.client.cfg.PagePath, nil)
		if err != nil {
			return nil, err
		}
		p.client.pageRequest(req)
		return req, nil
	}
	tokens, err := fetch(ctx, p, EndpointPage, build, parsePageTokens)
	if err != nil {
		return err
	}
	p.tokens = tokens
	p.tokensGen++
	return nil
}

func (p *WebProvider) renewTokens(ctx context.Context, usedGen int) (PageTokens, error) {
	p.tokensMu.Lock()
	defer p.tokensMu.Unlock()
	if p.tokensGen != usedGen && p.tokens.value != nil {
		return p.tokens, nil
	}
	if err := p.loadTokens(ctx); err != nil {
		return PageTokens{}, err
	}
	return p.tokens, nil
}

func tokensExpired(err error) bool {
	blocked, ok := errors.AsType[*BlockedError](err)
	return ok && blocked.MetaError == metaErrorTokensExpired
}

// withTokens sends a request with the page tokens. When Facebook says the
// tokens expired, it reads the page again once and sends the request again.
func withTokens[T any](ctx context.Context, p *WebProvider, call func(context.Context, PageTokens) (T, error)) (T, error) {
	tokens, gen, err := p.currentTokens(ctx)
	if err != nil {
		var zero T
		return zero, err
	}
	value, err := call(ctx, tokens)
	if !tokensExpired(err) {
		return value, err
	}
	tokens, renewErr := p.renewTokens(ctx, gen)
	if renewErr != nil {
		var zero T
		return zero, renewErr
	}
	return call(ctx, tokens)
}

func (p *WebProvider) SearchVideos(ctx context.Context, tag, cursor string) (SearchPage, error) {
	values := map[string]string{"tag": tag, "bsid": p.bsid, "tsid": p.tsid}
	return withTokens(ctx, p, func(ctx context.Context, tokens PageTokens) (SearchPage, error) {
		build := func(ctx context.Context) (*http.Request, error) {
			return p.client.graphQLRequest(ctx, p.client.cfg.Search, tokens, values, cursor)
		}
		return fetch(ctx, p, EndpointSearch, build, parseSearchPage)
	})
}

func (p *WebProvider) OwnerReels(ctx context.Context, ownerID, collectionID, cursor string) (ReelsPage, error) {
	cfg := p.client.cfg
	lang := cfg.CountLabelLanguage
	if cursor == "" {
		values := map[string]string{"owner_id": ownerID, "section_token": SectionToken(ownerID, cfg.SectionSuffix)}
		return withTokens(ctx, p, func(ctx context.Context, tokens PageTokens) (ReelsPage, error) {
			build := func(ctx context.Context) (*http.Request, error) {
				return p.client.graphQLRequest(ctx, cfg.ReelsSection, tokens, values, "")
			}
			return fetch(ctx, p, EndpointReelsSection, build, func(body []byte) (ReelsPage, error) { return parseReelsSection(body, lang) })
		})
	}
	if collectionID == "" {
		return ReelsPage{}, errors.New("facebook: a next Reels page needs the collection ID of the first page")
	}
	values := map[string]string{"collection_id": collectionID}
	return withTokens(ctx, p, func(ctx context.Context, tokens PageTokens) (ReelsPage, error) {
		build := func(ctx context.Context) (*http.Request, error) {
			return p.client.graphQLRequest(ctx, cfg.ReelsNext, tokens, values, cursor)
		}
		return fetch(ctx, p, EndpointReelsNext, build, func(body []byte) (ReelsPage, error) { return parseReelsNext(body, lang) })
	})
}

// SectionToken is the sectionToken of an owner's Reels section.
func SectionToken(ownerID, suffix string) string {
	return base64.StdEncoding.EncodeToString([]byte("app_section:" + ownerID + ":" + suffix))
}

// fetch sends a request, and once more after RetryAfter when Facebook or the
// network failed. A second failure is returned as it is: ErrServerError when
// Facebook answered 5xx, ErrUnreachable when no answer came.
func fetch[T any](ctx context.Context, p *WebProvider, endpoint Endpoint, build func(context.Context) (*http.Request, error), parse func([]byte) (T, error)) (T, error) {
	var zero T
	value, retry, err := attempt(ctx, p, endpoint, build, parse)
	if !retry {
		return value, err
	}
	if err := p.client.sleep(ctx, p.client.cfg.RetryAfter); err != nil {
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
			return fmt.Errorf("count today's facebook requests: %w", err)
		}
		if sentToday+c.inFlight >= c.cfg.MaxRequestsPerDay {
			return ErrLimitReached
		}
	}
	p.sent++
	c.inFlight++
	return nil
}

func (c *WebClient) finished() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.inFlight--
}

func (p *WebProvider) takeSlot(ctx context.Context) error {
	select {
	case p.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (p *WebProvider) freeSlot() { <-p.slots }

func attempt[T any](ctx context.Context, p *WebProvider, endpoint Endpoint, build func(context.Context) (*http.Request, error), parse func([]byte) (T, error)) (T, bool, error) {
	var zero T
	c := p.client
	// The slot is held for the request only, not for a retry wait (fetch
	// sleeps between attempts), so a wait never holds up other requests.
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
	if err := p.reserve(ctx); err != nil {
		return zero, false, err
	}
	defer c.finished()

	started := c.now()
	status, location, setCookies, body, sendErr := c.send(req, endpoint == EndpointPage)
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
	if err == nil {
		c.keepNewerCookies(setCookies)
	}
	record.Outcome, record.Detail = outcomeOf(err)
	if blocked, ok := errors.AsType[*BlockedError](err); ok {
		record.MetaError = blocked.MetaError
		if blocked.Redirect != "" {
			record.Detail += "; redirect " + blocked.Redirect
		}
		if blocked.MetaError == metaErrorTokensExpired {
			record.Outcome = OutcomeTokensExpired
		}
		if blocked.Reason == igdomain.StopUnrecognizedResponse {
			c.hand(c.unrecognized, endpoint, status, body)
		}
	}
	if logErr := c.record(ctx, record); logErr != nil {
		return zero, false, logErr
	}
	return value, false, err
}

// send sends a request. A page request follows Facebook's redirects within
// facebook.com by hand (Go would drop the cookie on a host change, such as
// www.facebook.com to web.facebook.com) and remembers the host it lands on.
// A redirect to a login or checkpoint page is returned, not followed.
func (c *WebClient) send(req *http.Request, followFacebook bool) (int, string, []*http.Cookie, []byte, error) {
	var setCookies []*http.Cookie
	for hop := 0; ; hop++ {
		req.Header.Set("Cookie", c.cookieHeader())
		resp, err := c.http.Do(req)
		if err != nil {
			if urlErr, ok := errors.AsType[*url.Error](err); ok && urlErr.Timeout() {
				return 0, "", setCookies, nil, errors.New("request timed out")
			}
			return 0, "", setCookies, nil, errors.New("request failed")
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
		resp.Body.Close()
		setCookies = append(setCookies, resp.Cookies()...)
		if readErr != nil {
			return resp.StatusCode, "", setCookies, nil, errors.New("reading the response failed")
		}
		location := resp.Header.Get("Location")
		if !followFacebook || resp.StatusCode < 300 || resp.StatusCode >= 400 || hop >= maxRedirects {
			return resp.StatusCode, location, setCookies, body, nil
		}
		next, err := req.URL.Parse(location)
		if err != nil || !c.followHost(next.Hostname()) || isLoginOrCheckpoint(next.Path) {
			return resp.StatusCode, location, setCookies, body, nil
		}
		c.keepNewerCookies(resp.Cookies())
		c.setBaseURL(next)
		redirected, err := http.NewRequestWithContext(req.Context(), http.MethodGet, next.String(), nil)
		if err != nil {
			return resp.StatusCode, location, setCookies, body, nil
		}
		redirected.Header = req.Header.Clone()
		req = redirected
	}
}

func facebookHost(host string) bool {
	host = strings.ToLower(host)
	return host == "facebook.com" || strings.HasSuffix(host, ".facebook.com")
}

func isLoginOrCheckpoint(path string) bool {
	path = strings.ToLower(path)
	return strings.Contains(path, "/login") || strings.Contains(path, "checkpoint")
}

func (c *WebClient) record(ctx context.Context, r RequestRecord) error {
	if err := c.log.Record(context.WithoutCancel(ctx), r); err != nil {
		return fmt.Errorf("record facebook request: %w", err)
	}
	return nil
}

func classify[T any](endpoint Endpoint, status int, location string, body []byte, parse func([]byte) (T, error)) (T, error) {
	var zero T
	switch {
	case status >= 300 && status < 400:
		lower := strings.ToLower(location)
		switch {
		case strings.Contains(lower, "checkpoint"):
			return zero, &BlockedError{Endpoint: endpoint, Reason: igdomain.StopCheckpoint}
		case strings.Contains(lower, "/login"):
			return zero, &BlockedError{Endpoint: endpoint, Reason: igdomain.StopLoginRequired}
		default:
			blocked := unrecognized(endpoint)
			blocked.Redirect = redirectLabel(location)
			return zero, blocked
		}
	case status == http.StatusTooManyRequests:
		return zero, &BlockedError{Endpoint: endpoint, Reason: igdomain.StopRateLimited}
	case status >= 200 && status < 300:
		if blocked := metaFailureIn(endpoint, body); blocked != nil {
			return zero, blocked
		}
		return parse(body)
	}
	if blocked := metaFailureIn(endpoint, body); blocked != nil && blocked.Reason != igdomain.StopUnrecognizedResponse {
		return zero, blocked
	}
	return zero, unrecognized(endpoint)
}

var (
	redirectSegment = regexp.MustCompile(`^[A-Za-z_.-]{1,40}$`)
	redirectHost    = regexp.MustCompile(`^[a-z0-9.-]{1,100}$`)
)

// redirectLabel names a redirect target for the request log without its query
// or any ID in its path.
func redirectLabel(location string) string {
	if location == "" {
		return "without a target"
	}
	u, err := url.Parse(location)
	if err != nil {
		return "unreadable"
	}
	label := ""
	if host := strings.ToLower(u.Hostname()); host != "" {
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
	if err == nil {
		return OutcomeOK, ""
	}
	return OutcomeOurError, ""
}

func (c *WebClient) pageRequest(req *http.Request) {
	for name, value := range c.cfg.PageHeaders {
		req.Header.Set(name, value)
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
}

func (c *WebClient) graphQLRequest(ctx context.Context, q GraphQLQuery, pageTokens PageTokens, values map[string]string, cursor string) (*http.Request, error) {
	q = q.forCursor(cursor)
	variables, err := renderVariables(q.Variables, values, cursor)
	if err != nil {
		return nil, err
	}
	tokens := pageTokens.tokens()
	form := c.cfg.graphQLForm(q, variables)
	form.Set("av", tokens.user)
	form.Set("__user", tokens.user)
	form.Set("fb_dtsg", tokens.fbDtsg)
	form.Set("jazoest", jazoest(tokens.fbDtsg))
	form.Set("lsd", tokens.lsd)
	if tokens.rev != "" {
		form.Set("__rev", tokens.rev)
	}
	if tokens.hsi != "" {
		form.Set("__hsi", tokens.hsi)
	}
	base := c.BaseURL()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+c.cfg.GraphQLPath, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	for name, value := range c.cfg.Headers {
		req.Header.Set(name, value)
	}
	req.Header.Set("User-Agent", c.cfg.UserAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Origin", base)
	req.Header.Set("Referer", base+"/")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-FB-LSD", tokens.lsd)
	req.Header.Set("X-FB-Friendly-Name", q.FriendlyName)
	return req, nil
}

func (c WebConfig) graphQLForm(q GraphQLQuery, variables []byte) url.Values {
	form := url.Values{}
	for name, value := range c.Form {
		form.Set(name, value)
	}
	form.Set("doc_id", q.DocID)
	form.Set("variables", string(variables))
	form.Set("fb_api_caller_class", "RelayModern")
	form.Set("fb_api_req_friendly_name", q.FriendlyName)
	return form
}

// RequestPreview is a request the engine would send, shown by fb-probe-check.
type RequestPreview struct {
	Name         string
	Method       string
	Path         string
	DocID        string
	FriendlyName string
	Variables    string
}

func (c WebConfig) Previews(tag, ownerID string) ([]RequestPreview, error) {
	const nextCursor = "NEXT_PAGE_CURSOR"
	const collectionID = "OWNER_REELS_COLLECTION_ID"
	previews := []RequestPreview{{Name: "page, for fb_dtsg and lsd (once per run)", Method: http.MethodGet, Path: c.PagePath}}
	graphQL := func(name string, q GraphQLQuery, values map[string]string, cursor string) error {
		q = q.forCursor(cursor)
		variables, err := renderVariables(q.Variables, values, cursor)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		previews = append(previews, RequestPreview{Name: name, Method: http.MethodPost, Path: c.GraphQLPath, DocID: q.DocID, FriendlyName: q.FriendlyName, Variables: string(variables)})
		return nil
	}
	search := map[string]string{"tag": tag, "bsid": "SEARCH_SESSION_UUID", "tsid": "SEARCH_TSID"}
	steps := []struct {
		name   string
		q      GraphQLQuery
		values map[string]string
		cursor string
	}{
		{"search, first page", c.Search, search, ""},
		{"search, next page", c.Search, search, nextCursor},
		{"reels tab, first page", c.ReelsSection, map[string]string{"owner_id": ownerID, "section_token": SectionToken(ownerID, c.SectionSuffix)}, ""},
		{"reels tab, next page", c.ReelsNext, map[string]string{"collection_id": collectionID}, nextCursor},
	}
	for _, s := range steps {
		if err := graphQL(s.name, s.q, s.values, s.cursor); err != nil {
			return nil, err
		}
	}
	return previews, nil
}

// renderVariables fills a variables template. "{{cursor}}" alone becomes the
// cursor, or null without one; other {{name}} placeholders are replaced inside strings.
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

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func newTSID() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1e16))
	if err != nil {
		return "0.5"
	}
	return fmt.Sprintf("0.%016d", n)
}
