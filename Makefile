# Studio composes published shared modules and its own modules through Manifold.
# tools/go.mod is isolated from the application's runtime graph.
MANIFOLD := GOWORK=off go tool -modfile=tools/go.mod manifold
APP := cmd/studio/manifold.yaml

.PHONY: setup runtime-deps build generate generate-check binary test vet typecheck scan ui-verify ui-tests pins-check check serve e2e prove-owned-module
.NOTPARALLEL:

setup: runtime-deps node_modules
	$(MANIFOLD) generate -f $(APP) --install-ui
	node scripts/bench-catalogue.mjs

# Source inspection needs the app's downloaded runtime sources, independently of the tool graph.
runtime-deps:
	GOWORK=off go mod download

# Build the actual source-plan web entries, then embed the page in bin/studio.
build: generate ui-verify
	npm run build
	go build -o bin/studio ./cmd/studio

generate: runtime-deps node_modules
	$(MANIFOLD) generate -f $(APP)
	node scripts/bench-catalogue.mjs

# The CLI compares regeneration in a disposable copy, including outputs under review.
generate-check: runtime-deps node_modules
	$(MANIFOLD) check -f $(APP)
	node scripts/bench-catalogue.mjs --check

binary: generate
	go build -o bin/studio ./cmd/studio

node_modules: package-lock.json
	npm ci
	@touch node_modules

test:
	./scripts/test-isolated go test -race ./...

vet:
	go vet ./...

typecheck: node_modules
	npm run typecheck

scan:
	python3 scripts/scan-public --ref HEAD

ui-verify: node_modules
	npm run ui:verify

ui-tests: node_modules
	npm run test:ui-gate
	npm run test:ui-copies

# Read the app-selected Substrate BOM; no maintained duplicate pin table.
pins-check:
	GOWORK=off go run github.com/hollis-labs/substrate/cmd/substrate pins check --app .

# Bounded subprocess harness with disposable HOME/XDG/data; no installed credentials.
e2e: build
	node scripts/e2e-smoke.mjs --out artifacts/e2e-smoke

# CI uses this same gate, including real browser checks at 1280 and 390.
check: scan generate-check pins-check ui-tests ui-verify typecheck build vet test e2e

# Optional adoption proof: extend only a disposable copy, with unchanged published dependencies.
prove-owned-module:
	node scripts/prove-owned-module.mjs

# Build, then serve with a throwaway data dir AND a throwaway home, so the agent config
# (~/.config/studio: keys and a rotate-on-use Warden credential) of a real install is never
# read. Set STUDIO_DATA_DIR / STUDIO_HOME / STUDIO_ADDR to choose; default address 127.0.0.1:8191.
# Studio has sign-in: on a new data dir this makes the owner first (`bin/studio identity setup`,
# user "dev", a random password printed here). It is a throwaway account in a throwaway data dir.
serve: build
	@set -e; unset XDG_CONFIG_HOME XDG_DATA_HOME XDG_CACHE_HOME XDG_STATE_HOME STUDIO_WARDEN_URL STUDIO_WARDEN_CREDENTIAL; \
	export HOME="$${STUDIO_HOME:-$$(mktemp -d)}" STUDIO_DATA_DIR="$${STUDIO_DATA_DIR:-$$(mktemp -d)}"; \
	echo "data dir $$STUDIO_DATA_DIR, home $$HOME"; \
	if [ ! -e "$$STUDIO_DATA_DIR/surface.db" ]; then \
		pw=$$(head -c 18 /dev/urandom | base64 | tr '+/' '-_'); \
		printf '%s\n' "$$pw" | ./bin/studio identity setup --username dev --display-name Developer; \
		echo "sign in at http://$${STUDIO_ADDR:-127.0.0.1:8191} as dev, password $$pw (throwaway: this data dir only)"; \
	else \
		echo "existing data dir: sign in with its owner, or run ./bin/studio identity setup-link --url http://$${STUDIO_ADDR:-127.0.0.1:8191} against it (with the same STUDIO_DATA_DIR and HOME) if it has none"; \
	fi; \
	exec ./bin/studio
