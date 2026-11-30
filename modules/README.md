# Studio's own modules

Each module is `modules/<id>/` (Go, importing only `github.com/hollis-labs/surface/module`) with its view in
`modules/<id>/web/index.tsx`. List the id in `cmd/studio/surface.yaml` and run `make generate`; the generator
finds a module here before it looks in Surface.

| Module | What it is |
|---|---|
| `media` | Studio's metered path to paid generation in the media suites, within the owner's spend limits (modules/media/README.md) |
| `assets` | The library of what the design and audio suites have made: an index, file serving, search, lineage, open in the Viewer (modules/assets/README.md) |
| `create` | Make an image, a sound effect, a voice line or music without the agent: the estimate as you go, generation through `media`, the result through `assets` (modules/create/README.md) |

## Agent profiles

`create` and `assets` bring a module agent profile in `profile/` (agent.md, context/, skills/), embedded with
`//go:embed all:profile` and `module.ProfileFS`: while the module's window is in front, the app's agent works as it
(the creative producer, the curator). `modules/profiles_test.go` loads every `modules/*/profile` as the app does
(libs agentdir beside a stand-in host.yaml, and Nanite's validators) and checks it carries nothing the app owns.

A module a second app needs moves to Surface.
