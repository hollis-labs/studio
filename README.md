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
make serve        # build, then serve http://127.0.0.1:8191 with a throwaway data dir
./bin/studio      # serve with the real data dir
```

Data lives under `$XDG_DATA_HOME/surface/studio`, or `STUDIO_DATA_DIR`. The address is `STUDIO_ADDR`.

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
  1. back up every SQLite store;
  2. install the binary;
  3. reload the Cerberus resource `studio`;
  4. poll `/healthz`.
- Run `scripts/predeploy-stores --target linux-studio` on the host first. It refuses when the live data dir holds a
  store `deploy.yaml` doesn't list; add any new module store there.
- After a deploy, `/api/version` reports the commit (`app_revision`, `app_modified`) and the Surface versions.
- The app agent's definition is kept here, in `agent/studio/agent.md`. `scripts/install-agent` puts it into the live
  agent directory (`$SURFACE_AGENTS_DIR/studio`, else `~/.config/studio/agents/studio`; pass `SURFACE_AGENTS_DIR` when
  the agent config sets `agents.dir`). It copies the live `agent.md` to `agent.md.<UTC time>.bak` beside it first,
  touches nothing else there (`host.yaml`, `.mcp.json` and credential files are never read or written), does nothing
  when the live file already matches, and refuses when the directory doesn't exist (the app plants it on its first
  run). Run `scripts/install-agent --dry-run` to see the diff first; restart Studio afterwards. It is a step on the
  host, by hand, not part of `fleet-install`.
