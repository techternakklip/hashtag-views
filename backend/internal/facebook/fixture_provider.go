package facebook

import (
	"context"
	"fmt"
	"io/fs"
	"sync"
)

// Call is one request a FixtureProvider answered.
type Call struct {
	Endpoint Endpoint
	Key      string
}

type fixtureResponse struct {
	body []byte
	err  error
}

// FixtureProvider answers the engine from recorded Facebook bodies, read by
// the same parsers as live answers. It sends nothing.
type FixtureProvider struct {
	files fs.FS
	lang  string

	mu        sync.Mutex
	responses map[Call]fixtureResponse
	calls     []Call
}

func NewFixtureProvider(files fs.FS) *FixtureProvider {
	return &FixtureProvider{files: files, lang: "en", responses: map[Call]fixtureResponse{}}
}

func SearchKey(tag, cursor string) string { return tag + "|" + cursor }

// ReelsKey names an owner's Reels page: the first page has no cursor.
func ReelsKey(ownerID, cursor string) string { return ownerID + "|" + cursor }

func (p *FixtureProvider) Serve(endpoint Endpoint, key, file string) error {
	body, err := fs.ReadFile(p.files, file)
	if err != nil {
		return fmt.Errorf("fixture %s: %w", file, err)
	}
	p.ServeBody(endpoint, key, body)
	return nil
}

func (p *FixtureProvider) ServeBody(endpoint Endpoint, key string, body []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.responses[Call{endpoint, key}] = fixtureResponse{body: body}
}

func (p *FixtureProvider) Fail(endpoint Endpoint, key string, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.responses[Call{endpoint, key}] = fixtureResponse{err: err}
}

func (p *FixtureProvider) Calls() []Call {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Call(nil), p.calls...)
}

func (p *FixtureProvider) RequestsSent() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.calls)
}

func (p *FixtureProvider) respond(ctx context.Context, endpoint Endpoint, key string) ([]byte, error) {
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	call := Call{endpoint, key}
	p.calls = append(p.calls, call)
	res, ok := p.responses[call]
	if !ok {
		return nil, fmt.Errorf("fixture: no %s response for %q", endpoint, key)
	}
	return res.body, res.err
}

func (p *FixtureProvider) SearchVideos(ctx context.Context, tag, cursor string) (SearchPage, error) {
	body, err := p.respond(ctx, EndpointSearch, SearchKey(tag, cursor))
	if err != nil {
		return SearchPage{}, err
	}
	return parseSearchPage(body)
}

func (p *FixtureProvider) OwnerReels(ctx context.Context, ownerID, collectionID, cursor string) (ReelsPage, error) {
	if cursor == "" {
		body, err := p.respond(ctx, EndpointReelsSection, ReelsKey(ownerID, ""))
		if err != nil {
			return ReelsPage{}, err
		}
		return parseReelsSection(body, p.lang)
	}
	if collectionID == "" {
		return ReelsPage{}, fmt.Errorf("fixture: a next Reels page of %s without its collection ID", ownerID)
	}
	body, err := p.respond(ctx, EndpointReelsNext, ReelsKey(ownerID, cursor))
	if err != nil {
		return ReelsPage{}, err
	}
	return parseReelsNext(body, p.lang)
}
