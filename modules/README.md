# Studio's own modules

Each module is `modules/<id>/` (Go, importing only `github.com/hollis-labs/surface/module`) with its view in
`modules/<id>/web/index.tsx`. List the id in `cmd/studio/surface.yaml` and run `make generate`; the generator
finds a module here before it looks in Surface.

| Module | What it is |
|---|---|
| `media` | Studio's metered path to paid generation in the media suites, within the owner's spend limits (modules/media/README.md) |
| `assets` | The library of what the design and audio suites have made: an index, file serving, search, lineage, open in the Viewer (modules/assets/README.md) |

A module a second app needs moves to Surface.
