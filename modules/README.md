# Studio's own modules

Each module is `modules/<id>/` (Go, importing only `github.com/hollis-labs/surface/module`) with its view in
`modules/<id>/web/index.tsx`. List the id in `cmd/studio/surface.yaml` and run `make generate`; the generator
finds a module here before it looks in Surface.

The first one is the Component Workbench. A module a second app needs moves to Surface.
