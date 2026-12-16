package instagram

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"meta-hashtag-views/internal/igdomain"
)

type Credentials struct {
	value *credentials
}

type credentials struct {
	username string
	password string
}

func NewCredentials(username, password string) (Credentials, error) {
	username = strings.TrimSpace(username)
	password = strings.TrimRight(password, "\r\n")
	switch {
	case username == "" && password == "":
		return Credentials{}, nil
	case username == "" || password == "":
		return Credentials{}, errors.New("IG_USERNAME and IG_PASSWORD go together: set both, or neither")
	}
	return Credentials{value: &credentials{username: username, password: password}}, nil
}

func (c Credentials) Set() bool { return c.value != nil }

func (c Credentials) String() string               { return "[redacted]" }
func (c Credentials) GoString() string             { return "[redacted]" }
func (c Credentials) LogValue() slog.Value         { return slog.StringValue("[redacted]") }
func (c Credentials) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
func (c Credentials) MarshalText() ([]byte, error) { return []byte("[redacted]"), nil }

var csrfTokenPattern = regexp.MustCompile(`"csrf_token":"([^"]+)"`)

func (p *WebProvider) SignIn(ctx context.Context) error {
	p.sessionMu.Lock()
	defer p.sessionMu.Unlock()
	return p.signIn(ctx)
}

func (p *WebProvider) signIn(ctx context.Context) error {
	c := p.client
	if !c.creds.Set() {
		return &BlockedError{Endpoint: EndpointLogin, Reason: igdomain.StopLoginRequired}
	}
	c.signInMu.Lock()
	defer c.signInMu.Unlock()
	p.tokens = PageTokens{}
	if gen := c.sessionGen.Load(); gen != p.sessionGen {
		p.sessionGen = gen
		return nil
	}
	p.signedIn.Store(true)
	c.dropSession("sessionid", "ds_user_id")

	loginPage := func(ctx context.Context) (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, c.cfg.BaseURL+c.cfg.LoginPagePath, nil)
	}
	if _, err := fetch(ctx, p, EndpointLoginPage, loginPage, p.readCSRFToken); err != nil {
		return err
	}
	session, err := fetch(ctx, p, EndpointLogin, p.loginRequest, p.readSignIn)
	if err != nil {
		return err
	}
	p.sessionGen = c.sessionGen.Add(1)
	if c.onSignedIn != nil {
		c.onSignedIn(session)
	}
	return nil
}

func (p *WebProvider) readCSRFToken(body []byte) (struct{}, error) {
	c := p.client
	if c.cookie("csrftoken") != "" {
		return struct{}{}, nil
	}
	match := csrfTokenPattern.FindSubmatch(body)
	if match == nil {
		return struct{}{}, unrecognized(EndpointLoginPage)
	}
	c.mergeSession([]*http.Cookie{{Name: "csrftoken", Value: string(match[1])}})
	return struct{}{}, nil
}

func (p *WebProvider) loginRequest(ctx context.Context) (*http.Request, error) {
	c := p.client
	creds := c.creds.value
	form := url.Values{}
	form.Set("username", creds.username)
	form.Set("enc_password", "#PWD_INSTAGRAM_BROWSER:0:"+strconv.FormatInt(c.now().Unix(), 10)+":"+creds.password)
	form.Set("queryParams", "{}")
	form.Set("optIntoOneTap", "false")
	form.Set("trustedDeviceRecords", "{}")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+c.cfg.LoginPath, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, errors.New("the sign-in request could not be built")
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", c.cfg.BaseURL+c.cfg.LoginPagePath)
	return req, nil
}

func (p *WebProvider) readSignIn(body []byte) (SessionCookie, error) {
	if err := parseLogin(body); err != nil {
		return SessionCookie{}, err
	}
	session, err := p.client.currentSession()
	if err != nil {
		return SessionCookie{}, unrecognized(EndpointLogin)
	}
	return session, nil
}

type loginPayload struct {
	Authenticated     bool   `json:"authenticated"`
	Status            string `json:"status"`
	Message           string `json:"message"`
	ErrorType         string `json:"error_type"`
	TwoFactorRequired bool   `json:"two_factor_required"`
	CheckpointURL     string `json:"checkpoint_url"`
}

func parseLogin(body []byte) error {
	var p loginPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return unrecognized(EndpointLogin)
	}
	message := strings.ToLower(p.Message)
	errorType := strings.ToLower(p.ErrorType)
	blocked := func(reason igdomain.StopReason) error {
		return &BlockedError{Endpoint: EndpointLogin, Reason: reason}
	}
	switch {
	case p.TwoFactorRequired:
		return blocked(igdomain.StopTwoFactorRequired)
	case p.Message == "checkpoint_required" || p.CheckpointURL != "":
		return blocked(igdomain.StopCheckpoint)
	case strings.Contains(message, "please wait a few minutes"):
		return blocked(igdomain.StopRateLimited)
	case p.Authenticated:
		return nil
	case p.Status == "ok",
		strings.Contains(errorType, "password"), strings.Contains(errorType, "user"), strings.Contains(errorType, "credential"),
		strings.Contains(message, "password"):
		return blocked(igdomain.StopLoginFailed)
	default:
		return unrecognized(EndpointLogin)
	}
}
