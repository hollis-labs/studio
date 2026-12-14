# Studio

Studio is the content and design app of the Manifold family: a [Surface](https://github.com/hollis-labs/surface)
app on [Substrate](https://github.com/hollis-labs/substrate). It puts Surface's desk (windows, the agent panel,
cards, the Components gallery) together with the modules a designer or content maker needs, and adds Studio's
own creative tools as modules of its own. The first is the Component Workbench.

Opinionated flows over existing tools: no DAW, no Photoshop.

Using it: [docs/guide.md](docs/guide.md).

## Build and run

Needs Go 1.26.11+ and Node 24+.

The published Manifold CLI v0.1.0 is pinned in the isolated `tools/go.mod`. Install the
page dependencies and generate the selected module wiring and registry closure:

```sh
npm ci
make setup
```

`setup`, `generate` and `generate-check` first run `make runtime-deps` to download the root
application's pinned Go dependencies. The isolated CLI's own build does not necessarily download
shared runtime sources; explicit app bootstrap lets readonly source inspection work on a fresh cache.

```sh
make build        # generate wiring, verify registry copies, build the page and bin/studio
make serve        # build, then serve http://127.0.0.1:8191 with a throwaway data dir and owner (it prints the sign-in)
./bin/studio      # serve with the real data dir
```

Data lives under `$XDG_DATA_HOME/surface/studio`, or `STUDIO_DATA_DIR`. The address is `STUDIO_ADDR`.

### Suite tokens (Warden)

The media suites (design, audio, video) accept a request only with `Authorization: Bearer <token>`: a Warden access
token for the suite's audience (`design-suite`, `audio-suite`, `video-suite`). Studio's suite clients (the `media`,
`create` and `assets` modules) get them from `internal/suiteauth`, configured by two environment variables, read once
at startup:

| Variable | |
|---|---|
| `STUDIO_WARDEN_URL` | Warden's base URL |
| `STUDIO_WARDEN_CREDENTIAL` | The app's Warden parent-credential file (rotate-on-use; the same file Surface core's agent mints from) |

- **Both unset:** no header is sent (development, tests, suites in warn mode). The log says which mode is active.
  Only one set, or a URL that isn't http(s): every suite call fails, naming the problem.
- **Set:** one token per audience, with the scopes `<aud>.read`, `<aud>.write` and `<aud>.generate`, asked for 15
  minutes and minted again about three minutes before it ends, never per request. Minting is the public Warden
  client's (`github.com/hollis-labs/warden/client`): it holds the file's `.lock` and honours its `.inflight` marker,
  which is what makes sharing the file with Surface core's minter safe. Studio never reads or writes the file itself.
- **No grant for a suite** (a new install, or a grant past its 90 days): Studio files a request for itself (that
  audience, the three scopes, 2160 h; Warden's `media-<suite>` rules grant it at once), logs it, and mints once
  more. At most one request per audience an hour.
- **A mint that fails** (a rotation with an unknown outcome, a refused parent, Warden away) fails the suite call
  with "no Warden token could be minted for <audience>"; nothing is sent to the suite and, for a paid call, nothing
  is charged. Nothing retries in a loop: for 30 s after a failure that audience's calls fail at once with the same
  error, and a rotation with an unknown outcome stops all minting from the file until an operator recovers it
  (Warden's runbook, "Recovering a rotation with an unknown outcome").
- Disposable instances never get them: `make serve`, `make e2e`, Stage and `scripts/test-isolated` start Studio
  without any `STUDIO_WARDEN_*`.

## Sign-in

Studio runs with sign-in (`auth: identity` in `cmd/studio/manifold.yaml`; Surface's `docs/sign-in.md`, Substrate's
`docs/identity.md`). The page, `/healthz` and GET/HEAD `/api/version` answer anyone; sign-in/setup routes also provide
their public entry points. Application data and `/mcp` require a credential: reading needs
`studio.read`, changing anything `studio.use`.

- **The owner.** Nobody can claim Studio from an open page. On the host, as the service's user and with the
  service's `STUDIO_DATA_DIR`, make a single-use link and open it within 30 minutes:
  `studio identity setup-link --url https://studio.example.com`. The page creates the owner and signs them in.
  (`studio identity setup --username <name>`, the password on stdin, does the same without a browser.)
- **Where people reach it.** Set these in the service's environment, not in this repository:
  - `STUDIO_PUBLIC_URL`: the address people use, e.g. `https://studio.example.com`. Its origin is accepted for
    sign-in, an https one makes the session cookie `Secure`, and passkeys use its host.
  - `STUDIO_TRUSTED_PROXIES`: comma-separated CIDRs of a TLS-terminating proxy in front (a tunnel, `tailscale serve`,
    Caddy), e.g. `127.0.0.1/32` for one on the same host. Only their `X-Forwarded-Proto` is believed.
- **Automation.** Scripts and agents use API keys, never a person's password, each with the narrowest scope it needs:
  `studio identity key create --name <client> --scope studio.read --out <new file>` for one that only reads; add
  `--scope studio.use` only when it changes things. The key is written once, mode 0600; send it as
  `Authorization: Bearer <key>`. Revoke it under **API keys** in the account menu, or with `DELETE /api/identity/keys/{id}`.
- **The CLI** (`studio desk`, `studio call …`) signs its calls with an operator key it makes on first use and keeps
  in the data directory (`operator.key`, 0600).
- **Disposable instances** (Stage's runs, `scripts/e2e-smoke.mjs`, `make serve`) make a throwaway owner of their own
  in their throwaway data dir; nothing of a real install is used.

## How it is put together

- `cmd/studio/manifold.yaml` lists the modules. `make generate` writes the Go wiring and
  `web/src/generated/studio.ts` and its source plan; everything else in `cmd/studio/` is generated
  and committed. `modules.core: none` plus the explicit selection preserves Studio's existing set.
  Make and CI use `GOWORK=off go tool -modfile=tools/go.mod manifold` from the app root;
  the CLI graph is separate from application dependencies.
- Shared collection modules mounted: chat, files, viewer, align, drafts, notes, diagram, builder, workbench, workflows,
  trackers, terminal, browser. Studio's own modules go in `modules/<id>/`: media, assets, create,
  bench (the Component Workbench), projects (projects and tags; it takes the id of the collection's projects
  module, which Studio does not mount) and stage (scripted demos of Studio recorded as MP4s) (modules/README.md).
- Stage's recordings are files in the data directory (`modules/stage/runs/<run id>/`), not rows; `stage.keep_runs`
  (default 50) bounds them. A run starts this binary as a disposable instance (throwaway HOME and data dir, its own
  port, media endpoints dead) and headless Chrome, each in its own process group, and stops both by group.
- Shared modules arrive from the `github.com/hollis-labs/manifold-modules` release selected in `go.mod` as
  `@manifold/modules/<id>`. Manifold writes the portable `web/src/generated/studio.sources.json`;
  `scripts/module-sources.ts` resolves it through the full readonly app Go graph. TypeScript and
  `surfacePage({ moduleSources })` consume those actual Go-cache source files with app-owned aliases intact.
- The page has a second entry, `web/specimen.html`: one gallery specimen alone, which the Component Workbench frames
  (modules/bench/README.md). `make generate` also writes `modules/bench/catalogue.json` from the gallery package.
- The page draws with the Surface registry components in `web/src/components/ui`, installed copies at the ref in
  `ui.lock.json`. They are never edited here: `npm run ui:verify` fails the build when one differs from the registry.

## One version line

Surface is pinned exactly and identically in `go.mod`, `package.json` (`@hollis-labs/surface-*`) and `ui.lock.json`
(`ref`), currently v0.29.0. The selected Substrate BOM is the authority for platform pins;
`make pins-check` reads it through the app-selected Substrate CLI. The shared collection and
isolated Manifold tool are separately versioned dependencies, with compatible runtime requirements.
To move: choose compatible published versions, update the exact Surface Go/npm/registry pins,
`npm install`, `npx surface-ui sync`, `go mod tidy`, `make setup`, then `make check`.
Do not add a second platform-version table, local replaces, copied shared sources, or fake SDK aliases.

## Releases and deploys

Before upgrading from Chat 0.3, drain any queued messages in the old browser sessions.
Chat 0.4 uses source-specific routes and cannot replay those older queues. Include
`modules/chat/chat.db` in host backups alongside the root `chat.db`. The first stores
roster preferences and connections, the second stores conversations. The first start
creates the roster store. Machine pairing and remote agents remain opt-in.

- `ci.yml` runs every check on pull requests and on `main`.
- `build.yml` builds on push to `main`, never on pull requests (the repository is public). It runs Substrate's
  `go-app-build`: tests on a hosted runner, the build on the self-hosted build runner. The artifact is
  `studio-<sha12>`, with `deploy.yaml` inside the tarball.
- `deploy.yaml` lets `fleet-install deploy studio --run <build run id> --repo hollis-labs/studio --target linux-studio`:
  1. back up every SQLite store, and sign-in's two key files (`identity-signing.key`, `operator.key`; a missing one
     is skipped);
  2. install the binary;
  3. reload the Cerberus resource `studio`;
  4. poll `/healthz`.
- Run `scripts/predeploy-stores --target linux-studio` on the host first. It refuses when the live data dir holds a
  store `deploy.yaml` doesn't list; add any new module store there.
- After a deploy, `/api/version` reports the commit (`app_revision`, `app_modified`) and the Surface versions. It
  is public for GET/HEAD and contains build metadata only; application data still needs a credential.
- **Suite tokens** (see "Suite tokens (Warden)"): set `STUDIO_WARDEN_URL` and `STUDIO_WARDEN_CREDENTIAL` in the
  service's env file, not in this repository, before the reload. Without them the suites refuse Studio's calls once
  they enforce tokens.
- **The first deploy with sign-in** (see "Sign-in"): set `STUDIO_PUBLIC_URL` (and `STUDIO_TRUSTED_PROXIES` behind a
  proxy) in the service's env file before the reload; afterwards run `studio identity setup-link --url <public URL>`
  on the host with the service's env and open the link; then give every client of Studio's `/api` or `/mcp` its own
  key (`studio identity key create … --out …`). Until the owner exists the page says how to make the link, and API
  calls without a key answer 401.
- The app agent's definition is kept here, in `agent/studio/agent.md`. `scripts/install-agent` puts it into the live
  agent directory (`$SURFACE_AGENTS_DIR/studio`, else `~/.config/studio/agents/studio`; pass `SURFACE_AGENTS_DIR` when
  the agent config sets `agents.dir`). It copies the live `agent.md` to `agent.md.<UTC time>.bak` beside it first,
  touches nothing else there (`host.yaml`, `.mcp.json` and credential files are never read or written), does nothing
  when the live file already matches, and refuses when the directory doesn't exist (the app plants it on its first
  run). Run `scripts/install-agent --dry-run` to see the diff first; restart Studio afterwards. It is a step on the
  host, by hand, not part of `fleet-install`.
