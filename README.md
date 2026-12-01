# Studio

Studio is the content and design app of the Manifold family: a [Surface](https://github.com/hollis-labs/surface)
app on [Substrate](https://github.com/hollis-labs/substrate). It puts Surface's desk (windows, the agent panel,
cards, the Components gallery) together with the modules a designer or content maker needs, and adds Studio's
own creative tools as modules of its own. The first is the Component Workbench.

Opinionated flows over existing tools: no DAW, no Photoshop.

Using it: [docs/guide.md](docs/guide.md).

## Build and run

Needs Go 1.26.11+ and Node 22+.

```sh
make build        # copy gate, generate the wiring, build the page, build bin/studio
make serve        # build, then serve http://127.0.0.1:8191 with a throwaway data dir and owner (it prints the sign-in)
./bin/studio      # serve with the real data dir
```

Data lives under `$XDG_DATA_HOME/surface/studio`, or `STUDIO_DATA_DIR`. The address is `STUDIO_ADDR`.

## Sign-in

Studio runs with sign-in (`auth: identity` in `cmd/studio/surface.yaml`; Surface's `docs/sign-in.md`, Substrate's
`docs/identity.md`). The page and `/healthz` answer anyone; every other `/api` and `/mcp` call needs a credential,
and reading needs `studio.read`, changing anything `studio.use`.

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

- `cmd/studio/surface.yaml` lists the modules. `make generate` writes the Go wiring and
  `web/src/generated/studio.ts`; everything else in `cmd/studio/` is generated and committed.
- Surface modules mounted: chat, files, viewer, align, drafts, notes, diagram, builder, workbench, workflows,
  trackers, terminal, browser. Studio's own modules go in `modules/<id>/`: media, assets, create,
  bench (the Component Workbench), projects (projects and tags; it takes the id of Surface's own projects
  module, which Studio does not mount) and stage (scripted demos of Studio recorded as MP4s) (modules/README.md).
- Stage's recordings are files in the data directory (`modules/stage/runs/<run id>/`), not rows; `stage.keep_runs`
  (default 50) bounds them. A run starts this binary as a disposable instance (throwaway HOME and data dir, its own
  port, media endpoints dead) and headless Chrome, each in its own process group, and stops both by group.
- Surface's modules arrive as `@surface/modules/<id>`, resolved by `surfacePage()` from the Surface Go module this
  repository requires.
- The page has a second entry, `web/specimen.html`: one gallery specimen alone, which the Component Workbench frames
  (modules/bench/README.md). `make generate` also writes `modules/bench/catalogue.json` from the gallery package.
- The page draws with the Surface registry components in `web/src/components/ui`, installed copies at the ref in
  `ui.lock.json`. They are never edited here: `npm run ui:verify` fails the build when one differs from the registry.

## One version line

Surface is pinned exactly and identically in `go.mod`, `package.json` (`@hollis-labs/surface-*`) and `ui.lock.json`
(`ref`). Substrate is the version that Surface release requires. To move: set all three to the new release,
`npm install`, `npx surface-ui sync`, `go mod tidy`, `make generate`, `make check`, and commit.

## Releases and deploys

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
  needs a credential (`curl -H "Authorization: Bearer $(cat <key file>)" …`); `/healthz` does not.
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
