.PHONY: dev dev-backend dev-frontend build test vet report export clean ig-probe ig-probe-check ig-probe-session ig-probe-login ig-probe-detail fb-probe fb-probe-check fb-probe-session fb-probe-owner

HASHTAG ?= gta
FORMAT ?= csv
OUT ?= ./exports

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

report:
	cd backend && go run ./cmd/meta-views report --hashtag "$(HASHTAG)"

export:
	cd backend && go run ./cmd/meta-views export --hashtag "$(HASHTAG)" --format "$(FORMAT)" --out "../$(OUT)"

clean:
	rm -rf bin backend/meta-views frontend/dist

# Instagram, read by our own engine (session cookie of the dummy account). One request at a time, paced.
# Check the config and the cookie, print the requests a probe would send. Sends nothing.
ig-probe-check:
	cd backend && go run ./cmd/meta-views ig-probe -check $(if $(tag),-tag=$(tag))

# Two requests: read the page tokens with the session, then one search.
ig-probe-session:
	cd backend && go run ./cmd/meta-views ig-probe -session $(if $(tag),-tag=$(tag)) $(if $(keep),-keep)

# Three requests: sign in as IG_USERNAME, save the session, read the page tokens with it.
ig-probe-login:
	cd backend && go run ./cmd/meta-views ig-probe -login

# One search-mode run against real Instagram, in the terminal. keep=1 keeps the answers in data/probe-responses/.
ig-probe:
	@test -n "$(tag)" || (echo "usage: make ig-probe tag=starwarsindo" && exit 1)
	cd backend && go run ./cmd/meta-views ig-probe -tag=$(tag) $(if $(keep),-keep)

# One post-detail request for one Reel (the engine does not use it).
ig-probe-detail:
	@test -n "$(code)" || (echo "usage: make ig-probe-detail code=DgYIAlyBaZ5" && exit 1)
	cd backend && go run ./cmd/meta-views ig-probe -detail=$(code) $(if $(keep),-keep)

# Facebook, read by our own engine (session cookie of the dummy account, FB_SESSION_COOKIE). One request at a time.
# Check the config and the cookie, print the requests a probe would send. Sends nothing.
fb-probe-check:
	cd backend && go run ./cmd/meta-views fb-probe -check $(if $(tag),-tag=$(tag))

# Two requests: read the page tokens with the session, then one search.
fb-probe-session:
	cd backend && go run ./cmd/meta-views fb-probe -session $(if $(tag),-tag=$(tag)) $(if $(keep),-keep)

# Two requests: the page tokens, then the first Reels page of one owner, with its rounded counts.
fb-probe-owner:
	@test -n "$(id)" || (echo "usage: make fb-probe-owner id=100044523785847" && exit 1)
	cd backend && go run ./cmd/meta-views fb-probe -owner=$(id) $(if $(keep),-keep)

# One run against real Facebook, in the terminal. keep=1 keeps the answers in data/fb-probe-responses/.
fb-probe:
	@test -n "$(tag)" || (echo "usage: make fb-probe tag=starwars" && exit 1)
	cd backend && go run ./cmd/meta-views fb-probe -tag=$(tag) $(if $(keep),-keep)
