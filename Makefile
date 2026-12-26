.PHONY: dev dev-backend dev-frontend build test vet clean ig-probe ig-probe-check ig-probe-session ig-probe-detail fb-probe fb-probe-check fb-probe-session fb-probe-owner

# Run backend (:8080) and frontend (:5173) together; Ctrl-C stops both.
dev:
	$(MAKE) -j2 dev-backend dev-frontend

dev-backend:
	cd backend && go run ./cmd/meta-views serve

dev-frontend:
	cd frontend && npm run dev

build:
	cd frontend && npm run build
	cd backend && go build -o ../bin/meta-views ./cmd/meta-views

test:
	cd backend && go test -v -race ./...
	cd frontend && npm test && npm run build

vet:
	cd backend && go vet ./...

clean:
	rm -rf bin backend/meta-views frontend/dist

# Instagram, read by our own engine (session cookie of the dummy account). Search pages one at a time, then IG_CONCURRENCY owners at once.
# Check the config and the cookie, print the requests a probe would send. Sends nothing.
ig-probe-check:
	cd backend && go run ./cmd/meta-views ig-probe -check $(if $(tag),-tag='$(tag)')

# Two requests: read the page tokens with the session, then one search.
ig-probe-session:
	cd backend && go run ./cmd/meta-views ig-probe -session $(if $(tag),-tag='$(tag)') $(if $(filter 1 true,$(keep)),-keep)

# One search-mode run against real Instagram, in the terminal. keep=1 (or keep=true) keeps the answers in data/probe-responses/.
ig-probe:
	@test -n "$(tag)" || (echo "usage: make ig-probe tag=starwarsindo" && exit 1)
	cd backend && go run ./cmd/meta-views ig-probe -tag='$(tag)' $(if $(filter 1 true,$(keep)),-keep)

# One post-detail request for one Reel (the engine does not use it).
ig-probe-detail:
	@test -n "$(code)" || (echo "usage: make ig-probe-detail code=DgYIAlyBaZ5" && exit 1)
	cd backend && go run ./cmd/meta-views ig-probe -detail='$(code)' $(if $(filter 1 true,$(keep)),-keep)

# Facebook, read by our own engine (session cookie of the dummy account, FB_SESSION_COOKIE). Each run reads FB_CONCURRENCY Reels tabs at once.
# Check the config and the cookie, print the requests a probe would send. Sends nothing.
fb-probe-check:
	cd backend && go run ./cmd/meta-views fb-probe -check $(if $(tag),-tag='$(tag)')

# Two requests: read the page tokens with the session, then one search.
fb-probe-session:
	cd backend && go run ./cmd/meta-views fb-probe -session $(if $(tag),-tag='$(tag)') $(if $(filter 1 true,$(keep)),-keep)

# Two requests: the page tokens, then the first Reels page of one owner, with its rounded counts.
fb-probe-owner:
	@test -n "$(id)" || (echo "usage: make fb-probe-owner id=100044523785847" && exit 1)
	cd backend && go run ./cmd/meta-views fb-probe -owner='$(id)' $(if $(filter 1 true,$(keep)),-keep)

# One run against real Facebook, in the terminal. keep=1 (or keep=true) keeps the answers in data/fb-probe-responses/.
fb-probe:
	@test -n "$(tag)" || (echo "usage: make fb-probe tag=starwars" && exit 1)
	cd backend && go run ./cmd/meta-views fb-probe -tag='$(tag)' $(if $(filter 1 true,$(keep)),-keep)
