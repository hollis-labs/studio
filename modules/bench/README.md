# Component Workbench (`bench`)

Preview any of Surface's gallery specimens live, in Studio's real theme and installed registry components, mark what
you see, discuss it with the agent (the design reviewer profile), and export the feedback as a note. The
**Component Workbench** view (`bench/main`, in the apps menu) has:

- **The catalogue** at the side: every specimen of the gallery (`SPECIMENS`, about 210), grouped by section, with a
  search over title, id, item, variant and state. In a narrow window it is a picker in the header.
- **The stage**: a frame of `/specimen.html?specimen=<id>&palette=&theme=&type=` at the chosen viewport width (390,
  768 or 1280 CSS px), scaled down to fit when the stage is narrower ("1280 at 62%"). Its height follows the height
  the page posts (`{source: "surface-gallery", specimen, height}`).
- **The looks**: palette (`GALLERY_PALETTES`, labelled with their mode), mode (the palette's own, light or dark), type
  (mixed or mono) and viewport, per frame.
- **Compare**: frame B with a look of its own, side by side when the stage is 700 px or wider, stacked below that, and
  one frame at a time with an A/B switch in a narrow window.
- **Marks**: with **Mark** on, drag a box or click for a pin on a frame, then type the comment (Viewer's way). Marks
  are the core's, on ref `bench:<specimen id>`, with the anchor
  `{specimen, palette, theme, type, viewport, x, y, w, h}` (theme is the mode drawn; the box is fractions of the
  frame). A frame shows the open marks made in its look; the list beneath shows every open mark on the specimen with
  reply, resolve and show (which moves frame A to the mark's look when it is in none of the frames).
- **Export feedback** (`POST /api/m/bench/export`) builds Markdown (the specimen's id, title, item, variant and state;
  the looks; each open mark with where it points and its thread; a count of resolved marks) and runs `notes.new`
  `{title: "Workbench: <specimen title>", text}`, which creates the note and opens it. **Copy as markdown**
  (`POST /api/m/bench/markdown`) puts the same text on the clipboard.

The looks and the specimen are the window's args (`{specimen, a: {palette, theme, type, viewport}, compare, b}`), so
reopening restores them. The window reports `kind: data`, `ref: bench:<specimen>` and a `selection` naming the looks;
its `Describe` adds the specimen's item, variant, state, the frames' looks and the open mark count to the agent's
context.

## The specimen page

`web/specimen.html` and `web/src/specimen.ts` (`mountSpecimen` from `@hollis-labs/surface-page/gallery`) with
`web/src/specimen.css` (Tailwind, the installed theme, an `@source` for the page package), as Surface's
`registry/README.md` ("One specimen on its own page") lays out. It is a second input in `web/vite.config.ts`, so both
`make build` (`go tool surface build`) and the fleet build's `ui_cmd` (`npx vite build`) put `specimen.html` into
`cmd/studio/webui/dist`, which the binary embeds. The core serves any file in the embedded page, so
`/specimen.html` needs no route of the module's.

## The catalogue

`catalogue.json` is generated: `scripts/bench-catalogue.mjs` (run by `make generate`) loads
`@hollis-labs/surface-page/gallery` through Vite's SSR loader with the app's `@` alias and writes its `SPECIMENS`,
`GALLERY_SECTIONS` and `GALLERY_PALETTES` (id, name, mode), with ui.lock.json's registry template and ref. The module
embeds it (the Go tools, the export) and serves it to the view (`GET /api/m/bench/catalogue`), so the page and the
agent read one list. CI's "Generated wiring and the bench catalogue are current" step fails when it is stale, and
`TestCatalogueMatchesSurface` compares its ids with `web/src/gallery/specimen-ids.json` in the Surface Go module
`go.mod` requires.

This was chosen over the page registering the catalogue with the server: the Go side has the list before any page
has opened (the agent can search and mark with no window open), and staleness is caught at build time, not at run
time.

## Agent tools

| Tool | Level | What |
|---|---|---|
| `bench_open` | act | Open the bench (or move the open one) on a specimen and look; `compare` gives frame B |
| `bench_specimens` | read | Search the catalogue (`query`, `section`, `item`, `limit`); lists the sections and palettes too |
| `bench_marks` | read | The marks on a specimen with where they point and their replies (`include_resolved`) |
| `bench_mark` | write | Pin a comment to a box or pin (`x`, `y`, `w`, `h` as fractions); the look defaults to the bench window's frame A when it shows that specimen |
| `bench_export` | act | The feedback as a note, opened (the bench window's specimen and looks by default) |
| `bench_source` | read | The registry item's source behind a specimen (or by `item`) at Studio's pinned Surface ref |

`bench_source` fetches only `https://raw.githubusercontent.com/hollis-labs/surface/<ref>/registry/r/<item>.json`,
where `<ref>` is the lock's ref and `<item>` a registry item name; any other host, path, ref, port, query or name is
refused before anything is sent, and redirects are not followed. Downloads are capped at 1 MiB, each file at 40,000
characters for the agent. An answer is kept for the life of the process (the file at a tag does not change); a
failure is not kept and is reported in a line.

## The design reviewer profile

`profile/` (embedded with `module.ProfileFS`): `agent.md` (the design reviewer: read what is in front, read the source,
mark precisely, propose changes in prose and snippets, never edit Surface or Studio files, export on request), and
`context/workbench.md` (the window, the tools, the anchors) and `context/taste.md` (a summary of Surface's
`docs/taste.md` and `docs/building-a-view.md` at the pinned version).

## Store

None. Marks are the core's (`surface.db`), notes are the Notes module's. Nothing to add to `deploy.yaml`.

## Not done here

- Proposing code changes back to Surface (branches, pull requests) is out of scope.
- Mark boxes are drawn with theme role classes on plain elements, as Surface's Viewer does: the registry has no
  component for a region mark inside a container (`AttentionLayer` draws in viewport coordinates over the whole page).
