# Assets (`assets`)

The library of everything the design suite (images, vectors, 3D models) and the audio suite (voice, sound effects,
music) have made. The module keeps an index of the suites' assets, serves their files to the page, and gives the agent
search, the full record with its lineage, and a way to open an asset in the Viewer. The **Assets** view
(`assets/library`, in the apps menu) is the library.

It only reads. The only suite tools it calls are `<suite>_assets_list` and `<suite>_assets_get`, which are free, and
its client refuses any other tool name. Making something new, variations included, goes through the media module and
its spend limits (see [Variations](#variations)). Video is not covered: it has no canonical source yet.

## Tools

| Tool | Level | |
|---|---|---|
| `assets_search` | read | `query` (every word must match the prompt, provider, model, tool or id), `suite`, `kind`, `provider`, `since` (a date, an RFC 3339 time or an age such as `7d`), `sort` (`newest`, `oldest`, `cost`), `limit` (20 by default, 100 at most), `include_missing`. Returns compact rows: id, suite, kind, clipped prompt, provider and model, cost, created. |
| `assets_get` | read | One asset in full: the manifest's fields, its parents and children, and whether a variation can be made of it. |
| `assets_open` | act | Opens the asset's file in the Viewer. |

## The index

`<data>/modules/assets/assets.db`, with one table, `assets`, keyed by (suite, asset_id). It holds the list fields
(created_at, kind, format, width, height, duration_s, provider, model, tool, prompt, file, parents), the manifest's
fields (cost_usd, cost_note, params, job_id, sha256, bytes, mime, license_note, ai_generated), a hash of the list
entry, `synced_at`, and a `missing` flag. It is in `deploy.yaml`'s preflight backups.

**Sync** runs at start (in the background), every `sync_minutes`, and when the view's **Sync now** asks:

1. List each suite with a limit of 100000. The suites have no cap of their own: `store.list_assets` in
   shared-services (at 4d344fe) reads every manifest and slices to the limit.
2. Read the full manifest (`<suite>_assets_get`) only for entries that are new, whose list fields changed (their hash
   differs), or whose manifest has not been read yet. Up to four reads run at once per suite.
3. Mark `missing` whatever the suite no longer lists. The row stays, so lineage still names it. If it comes back, it is
   unmarked.
4. Publish `assets.changed` when anything changed, or when a suite's state did.

The two suites sync side by side. One that is down or hangs doesn't hold up the other, and the view shows each one's
state (`ok`, `syncing`, `down` with the error, or `never`). What the index last read of a down suite stays searchable.
`assets_search` says when a suite is behind.

Search uses `LIKE` on prompt, provider, model, tool and id, with every word required. The index holds hundreds of
rows, not millions, so FTS5 isn't worth it.

## Files

`GET /api/m/assets/file/{suite}/{id}` streams an asset's file with its type (the manifest's `mime`, otherwise by
extension) and Range support (`http.ServeContent`), so audio and video can seek. The id is looked up in the index and
the path comes from the suite's manifest, never from the request. The file is served only when, after
`filepath.EvalSymlinks`, it is a regular file inside that suite's configured home (resolved the same way).
Anything else is a 404: an unknown id, a missing asset, a path that climbs out, a symlink that leads out, a sibling
directory whose name starts with the home's. Responses carry `X-Content-Type-Options: nosniff` and a sandboxing CSP,
so an SVG opened on its own can't run script on the app's origin.

## Opening in the Viewer (interim)

The Viewer opens a file in one of Files' places (its ref is `viewer:<place>:<path>`). Until Surface ships declared
places, the only place Studio can count on is Files' default `home`, which is the user's home directory. So
`assets_open` (and the view's **Open in Viewer**) runs `viewer.open` with `{place: "home", path: <the file relative
to the home>}`. The file must first pass the same containment check as serving. A file outside the home is refused
with a clear error. This is in one function, `openInViewer` in `files.go`. When declared places land, it becomes a
place of the module's own.

## Variations

The design suite has no variations op. `design_edit`'s ops are `edit` (a model edit with a prompt), `remove_bg` and
`upscale`, and `design_generate` takes no parent. So **Variations** on a design raster made by `design_generate`
runs the same request again through the media module: `POST /api/m/media/run` with `media_image_generate`, the
manifest's prompt and its `params` (provider, model, size, transparent, style, quality, output), `n: 1` and no seed.
`params.model` is used rather than the manifest's `model`, which is the provider's answer (retro-diffusion records
`rd_fast` for a request of `rd_fast__default`). That route runs the media tool's own code, so the estimate, the
limits, the approval card and the ledger all apply. The suite records no parent for the new image. Images made any
other way (edits, imports, conversions) say why they have no variation.

## Projects

The detail pane shows the projects an asset belongs to as cite chips (`studio.project:<slug>`), each marked
**made** (a media call under that project made it) or **assigned**, and an **Add to project…** picker for the
active projects it is not in. Both are the projects module's routes (`GET /api/m/projects/of_asset/{suite}/{id}`,
`POST /api/m/projects/project/{slug}/assets`); the section is left out when the app has no projects module. The
library has no project filter yet.

## Settings

All of these are owner-only. The reads carry the suite's Warden token (`design-suite`, `audio-suite`) when
`STUDIO_WARDEN_URL` and `STUDIO_WARDEN_CREDENTIAL` are set (README, "Suite tokens (Warden)"); a suite whose token
can't be minted shows as down with that reason.

| Key | Default | |
|---|---|---|
| `design_url` | `http://127.0.0.1:8110/design-suite` | Design suite MCP endpoint (the media module keeps its own) |
| `audio_url` | `http://127.0.0.1:8112/audio-suite` | Audio suite MCP endpoint |
| `design_home` | `~/design-suite` | Files are served only from inside it |
| `audio_home` | `~/audio-suite` | Files are served only from inside it |
| `sync_minutes` | `10` | 0: only at start and on demand |

## The agent profile

`profile/` is the **curator**, who the app's agent is while the Assets window is in front: it finds assets, explains
their lineage, opens them in the Viewer for marks, and proposes variations through `media_image_generate` with the
cost stated first. Embedded with `//go:embed all:profile` and `module.ProfileFS`.

The view follows `args.selected` (`"<suite>/<id>"`) when it is opened again with new args, so the Create view's
**Show in Assets** selects the asset in a window that is already open.

## Routes

`GET /search`, `GET /status`, `POST /sync`, `GET /asset/{suite}/{id}`, `GET /file/{suite}/{id}`,
`POST /open/{suite}/{id}`, all under `/api/m/assets/`.
