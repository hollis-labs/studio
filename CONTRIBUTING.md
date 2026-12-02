# Contributing

1. **Branch** as `<type>/<short-slug>` (`feat`, `fix`, `docs`, `chore`). Change one thing.
2. **Run the checks:** `make check` (generation, BOM, public scan, copy gates, typecheck, Vite/Go build,
   vet, race tests and browser checks). After editing
   `cmd/studio/manifold.yaml`, run `make generate` and commit what it writes; CI fails when the wiring is stale.
   `make e2e` builds, then opens every menu view in headless Chrome at 1280 and 390 (needs Chrome; CI runs it too).
   Shared Go/web implementations resolve from the published collection through the generated source plan;
   keep the Manifold CLI in `tools/go.mod`, separate from the runtime graph. Use published tool releases
   and verify their checksums.
   `make prove-owned-module` separately builds a disposable app-owned extension with unchanged dependency pins;
   it does not start Studio or contact a model/provider.
3. **Open a pull request** against `main`. Say what it does, what it leaves alone, and which checks ran with what came back.

Commit subjects are conventional commits: type, optional scope, colon, summary.

## Things that matter here

- **The repository is public.** No secrets, host names, private addresses or personal paths, in files, commits or
  pull requests. `make scan` (`scripts/scan-public`) checks the tree and the history, and CI runs it first.
- **Never edit `web/src/components/`.** Those are registry copies. A different look is a change in Surface's
  registry or theme, released and synced here. An app-wide look of Studio's own goes under `:root` in
  `web/src/index.css`, nowhere else.
- **A module imports `github.com/hollis-labs/surface/module` and nothing else of Surface.** A core change it needs is a
  Surface change, made there.
- **Keep `cmd/studio/webui/dist/.gitkeep`.** `go:embed` needs it; don't commit a built page.
- **Experiments use a throwaway `STUDIO_DATA_DIR` and a throwaway `HOME`** and all XDG config/data/cache/state/runtime
  roots. `scripts/test-isolated` gives Go tests an environment without inherited credentials; the browser harness
  does the same for its bounded subprocesses. With only the data dir set, a local Studio reads the installed agent config in
  `~/.config/studio`, including a rotate-on-use Warden credential. A test run killed mid-mint strands it, and
  the installed app's minting stops until an operator re-enrolls. `make serve` isolates both.
- **Studio has sign-in** (README, "Sign-in"). On a new data dir `make serve` makes a throwaway owner first and prints
  the user (`dev`) and a random password: sign in with those. Serving yourself with `./bin/studio` and a throwaway
  `STUDIO_DATA_DIR` and `HOME`, make the owner with the same two variables set:
  `printf '%s\n' '<a throwaway password, 12+ characters>' | ./bin/studio identity setup --username dev`. Scripts call
  the API with a key: `./bin/studio identity key create --name dev-script --scope studio.read --out <new file>`.
