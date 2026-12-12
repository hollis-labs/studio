# Projects (`projects`)

Projects and tags: what work is for. A project (the Glitch / Channel 404 series, game dev assets) has a name, a
description and tags, the buckets spend is tied to (`sandbox`, `homebrew`, `game-dev`, `the-city`). One project is
current. The media module records every paid call under the current project (or the one the call names) with the
project's tags and the call's own, so spend can be read per project and per tag. A project also collects its assets
(what its calls made, and any assigned by hand) and links to related things anywhere in the system, by reference.

Studio mounts this module under the id `projects`; Surface's own `projects` module (the agent's project notes) is not
mounted, and the generator finds `modules/projects` here first.

## The view

**Projects** (`projects/main`, in the apps menu): the projects with their tags, spend (today, 7 days, all time) and
asset count, the current one marked, with search, a tag filter and **Archived**. A click opens the detail beside the
list (in a narrow window, in place of it, with Back):

- the description and the tags, edited in place (known tags are offered);
- the **Kit**, read-only: its slug, current version (of how many), title, and the identity, variant and voice ids
  calls can name, from the design suite now; with **Use Kit**, a picker of the design suite's Kits (and **No Kit**) to
  set or clear it;
- **Set as current** / **Clear current**, **Archive** / **Restore**;
- spend today, over 7 days and all time, by provider and by tag;
- the assets: made under the project (the media ledger) and assigned, with previews from the assets module's file
  route; a click opens the asset in **Assets**;
- **Related**: the links as cite chips, each with its label and who added it, and a field to add one.

**New project** opens the same pane as a form: name (the slug is made from it), description, tags.

The window reports `kind: data`, `ref: studio.project:<slug>` while a project is open (`projects:list` otherwise).

## Tools

| Tool | Level | |
|---|---|---|
| `projects_list` | read | Projects with tags, spend, asset and link counts, `current` marked; every tag in use. Filters: `status` (active, archived, all), `query`, `tag`. |
| `projects_get` | read | One project whole: links, assets (made or assigned), spend today / 7 days / all time, by provider and by tag. |
| `projects_create` | write | `name`, optional `slug`, `description`, `tags`. It does not become current. |
| `projects_update` | write | `name`, `description`, `tags` (replace), `add_tags`, `remove_tags`, `status`, `kit`. Archiving the current project leaves none current. |
| `projects_link` | write | Relate a reference to a project with a label (`remove: true` takes it away). |
| `projects_assign_asset` | write | Assign `suite` / `asset_id` to a project (`remove: true` takes it away). |
| `projects_activate` | act | Make a project current (`""` or `none`: none). |

## What the agent sees

- **Every message**, whatever window is in front, carries the module's `Around` line:
  `Current project: Glitch / Channel 404 (studio.project:glitch-channel-404; tags glitch, video). media_* calls are
  recorded under it and its tags unless you pass project; say it when you generate.` With no current project it
  names the active ones; with no projects at all it says nothing.
- `projects_list` marks the current project; the media tools' `project` input says the current one is used when it
  is absent; each media result names the project in its cost line.
- With the Projects window in front, the `projects` slot puts these tools top of mind.
- The app agent's `agent.md`, the creative producer and the curator profiles each say how to work with projects.

## Commands (for other modules and the page)

The modules do not import each other; they run each other's commands.

| Command | |
|---|---|
| `projects.open` `{slug}` | Open the Projects view on a project (the cite chip's Open). In the palette as "Projects: open". |
| `projects.current` | `{slug, name, tags, kit}`, or `{}` when none is current. Hidden. The media module asks it on every call that names no project. |
| `projects.get` `{slug}` | `{found: true, slug, name, tags, status, kit}` or `{found: false}`. Hidden. The media module asks it for an explicit project. |
| `projects.assign_asset` `{project, suite, asset_id}` | `{added}`. Hidden. |
| `projects.of_asset` `{suite, asset_id}` | `{projects: [{slug, name, tags, made, assigned}]}`. Hidden. |

## The Kit

A project may point at a media **Kit**: a versioned style bible owned by the design suite (see the media module's
README, **Media Kits**). The project keeps only the slug. The media module reads the Kit on each image or voice call
under the project and pins its current version. Studio does not edit Kits.

- **Setting it.** `kit` through `projects_update` or `POST project/{slug}` (the owner at the page or the agent). The
  slug is checked against the design suite's Kits through the media module's `media.kits` command (`design_kit_list`,
  archived ones included). An unknown slug is refused with the Kits there are. So is an archived or unreadable Kit, and
  so is any slug when the Kits cannot be listed: nothing changes. `""` (or `none`) clears it without asking.
- **Showing it.** `projects_get`, `GET project/{slug}` and the view carry `kit_info`: the media module's `media.kit_get`
  summary (`design_kit_get` now: ref, version, title, the ids calls can name). When it cannot be read, `kit_note` says
  why and the slug stays. `GET kits` lists the design suite's Kits for the picker.
- **The agent** sees the Kit in the `Around` line of the current project, and in `projects_get`.

This module asks the media module's `media.spend` command (`{project?, tag?, since?, asset?}`) for spend, for what a
project's calls made, and for the projects an asset was made under. Without the media module, or when it fails,
projects carry no spend (the view says so) and only their assigned assets; nothing else stops working.

## Routes

`/api/m/projects/…`: `GET list` (`status`, `q`, `tag`), `POST projects`, `GET project/{slug}`, `POST project/{slug}`
(a change: `name`, `description`, `tags`, `add_tags`, `remove_tags`, `status`, `kit`), `GET kits`, `GET current`, `POST current`
(`{slug}`), `POST|DELETE project/{slug}/links` (`?ref=` to delete), `POST|DELETE project/{slug}/assets`
(`?suite=&asset_id=` to delete), `GET of_asset/{suite}/{id}`. Links added through the routes are the owner's; through
the tools, the agent's. Every change publishes `projects.changed`.

## References

The reference kind `studio.project` (`studio.project:<slug>`): the chip resolves to the project's name, status
(current, active, archived), tags and all-time spend; the record adds spend today and over 7 days, the asset count,
and a Markdown body with the description, tags, related links and assets. Opening it runs `projects.open`. The
agent resolves it with `cite_resolve`.

Inline detection (a chip appearing wherever `studio.project:<slug>` is written in free text) needs a kind in
Surface's page detector (`web/src/cite/core`), which is a Surface change and not made. Studio's own views draw the
chips themselves with `CiteRef`; a link written as `studio.project:<slug>` in a project's Related list is drawn that
way too. Other references in links (`tesseract:…`, `align:ap_…`, paths) go through `CiteText`, so they show as chips
where the page knows the kind, and resolve where the app mounts a resolver for it (Studio resolves Align and
Trackers, not Tesseract or the Registry).

## Store

`<data>/modules/projects/projects.db` (in `deploy.yaml`'s preflight backups):

- `projects`: slug (lower case letters, digits, dashes; not `none` or `all`), name, description, tags (JSON),
  status (`active`, `archived`), kit (a media Kit's slug, `''` for none; migration `0002_kit.sql`), created_at, updated_at;
- `links`: project, ref, label, added_by (`owner`, `agent`), created_at; one row per project and ref;
- `project_assets`: project, suite, asset_id, added_at; the assets assigned by hand;
- `state`: the current project (`current`). It is module state rather than an owner setting because the agent may
  switch it.

Projects are archived, not deleted. Tags are made the way the media module makes them: lower case letters and
digits, dashes between, at most 40 characters, at most 20 a project.

## Not yet

- Inline `studio.project:` detection in free text (a Surface detector change; paused).
- A project filter in the Assets library.
- Spend limits per project: the limits are the media module's, on the whole day.
