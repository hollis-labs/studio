# Studio: a Surface app (bin/studio). Surface's modules come from hollis-labs/surface;
# Studio's own modules live in modules/.
SURFACE := go tool surface
APP     := cmd/studio/surface.yaml

.PHONY: build generate binary test vet typecheck scan ui-verify check serve e2e

# The page and the binary: bin/studio. The copy gate runs first; an edited registry copy fails the build.
build: ui-verify
	$(SURFACE) build -f $(APP)

# Regenerate the wiring after editing cmd/studio/surface.yaml, and the Component Workbench's
# specimen catalogue (modules/bench/catalogue.json) from the installed gallery package.
generate: node_modules
	$(SURFACE) generate -f $(APP)
	node scripts/bench-catalogue.mjs

# The binary only, with whatever page was last built.
binary: generate
	go build -o bin/studio ./cmd/studio

node_modules: package-lock.json
	npm ci
	@touch node_modules

test:
	go test -race ./...

vet:
	go vet ./...

typecheck: node_modules
	npx tsc --noEmit -p tsconfig.json

scan:
	python3 scripts/scan-public --ref HEAD

ui-verify: node_modules
	npm run ui:verify

# Every menu view of the built app in headless Chrome at 1280 and 390, plus Studio's own checks.
# Throwaway HOME and data dir, every suite endpoint dead: safe on a developer machine.
e2e: build
	node scripts/e2e-smoke.mjs

# What CI runs, in order.
check: scan ui-verify typecheck build vet test

# Build, then serve with a throwaway data dir AND a throwaway home, so the agent config
# (~/.config/studio: keys and a rotate-on-use Warden credential) of a real install is never
# read. Set STUDIO_DATA_DIR / STUDIO_HOME / STUDIO_ADDR to choose; default address 127.0.0.1:8191.
# Studio has sign-in: on a new data dir this makes the owner first (`bin/studio identity setup`,
# user "dev", a random password printed here). It is a throwaway account in a throwaway data dir.
serve: build
	@set -e; unset XDG_CONFIG_HOME XDG_DATA_HOME XDG_CACHE_HOME XDG_STATE_HOME; \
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
