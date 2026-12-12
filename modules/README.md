# Studio's own modules

Each module is `modules/<id>/` (Go, importing only `github.com/hollis-labs/surface/module` of Surface; Studio's own
`internal/` packages, such as `internal/suiteauth` for the suites' Warden tokens, are fine) with its view in
`modules/<id>/web/index.tsx`. List the id in `cmd/studio/surface.yaml` and run `make generate`; the generator
finds a module here before it looks in Surface.

| Module | What it is |
|---|---|
| `media` | Studio's metered path to paid generation in the media suites, within the owner's spend limits (modules/media/README.md) |
| `assets` | The library of what the design and audio suites have made: an index, file serving, search, lineage, open in the Viewer (modules/assets/README.md) |
| `create` | Make an image, a sound effect, a voice line or music without the agent: the estimate as you go, generation through `media`, the result through `assets` (modules/create/README.md) |
| `projects` | Projects and tags: what work is for. The current project every media call is recorded under, spend per project and per tag, a project's assets and its related things by reference (`studio.project:<slug>`) (modules/projects/README.md) |
| `stage` | Scripted demos of Studio: a scenario of steps played in a disposable isolated Studio in headless Chrome and recorded as an MP4 with the time of each step; the director profile writes and runs them (modules/stage/README.md) |
| `bench` | The Component Workbench: a Surface gallery specimen live in any palette, mode, type style and viewport (or two side by side), marks over it, the design reviewer profile, and the feedback exported as a note (modules/bench/README.md) |

## Agent profiles

`create`, `assets`, `bench` and `stage` bring a module agent profile in `profile/` (agent.md, context/, skills/), embedded with
`//go:embed all:profile` and `module.ProfileFS`: while the module's window is in front, the app's agent works as it
(the creative producer, the curator, the design reviewer, the director). `modules/profiles_test.go` loads every `modules/*/profile` as the app does
(libs agentdir beside a stand-in host.yaml, and Nanite's validators) and checks it carries nothing the app owns.

Modules do not import each other (`crossmodule_test.go` checks it). They reach each other through commands
(`h.RunCommand`: `media.spend`, `projects.current`, `projects.get`, `projects.assign_asset`, `projects.of_asset`) and,
from the page, through each other's routes; each works when the other is absent.

A module a second app needs moves to Surface.
