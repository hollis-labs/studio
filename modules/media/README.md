# Media (`media`)

Studio's way to paid media generation. Agents make images, voice, sound effects and music only through this
module's tools. Each call gets an estimate, is checked against the owner's spend limits, and goes into a ledger
with what it actually cost. The **Media spend** view (`media/spend`, in the apps menu) shows the day.

The work is done by two MCP services, reached over streamable HTTP: the design suite (images) and the audio
suite (voice, sound effects, music). Video and 3D are not covered yet.

## Tools

| Tool | Calls | Level |
|---|---|---|
| `media_image_generate` | `design_generate` | act |
| `media_image_edit` | `design_edit` (`op` edit is paid; remove_bg and upscale are local and free) | act |
| `media_vectorize` | `design_vectorize` (local, free) | act |
| `media_voice` | `audio_tts` | act |
| `media_sfx` | `audio_sfx` | act |
| `media_music` | `audio_music` | act |
| `media_estimate` | none: what a media_* call would cost and whether the owner would be asked; calls no paid tool, writes nothing | read |
| `media_spend` | none: today's spend and the limits; a period's spend by provider, by project and by tag (`project`, `tag`, `since` filters); recent calls | read |

Inputs use the suite tools' own field names (`prompt`, `provider`, `model`, `size`, `n`, `seconds`, `duration_s`,
...). The suite's `override_cap` is never passed on. Every generation tool also takes `timeout_seconds` (how long to
wait for the owner's answer when approval is needed: 600 by default, 3600 at most) and `wait_seconds` (how long to
wait for the suite's job: 300 by default, 1800 at most).

Every generation tool also takes `project` (a project's slug; `""` or `none` for no project) and `tags` (a list, or
one comma-separated string). See **Projects and tags** below. Neither is passed to the suite.

`media_image_generate`, `media_image_edit` (op `edit` only) and `media_voice` also take `kit` (a media Kit: `slug` or
`slug@n`; `none` for no Kit) and the ids a Kit names: `identity`, `variant` and `framing` for images, `character` for
voice. See **Media Kits** below.

The tools are at the act level on purpose. The spend policy decides when the owner is asked. At the write level,
the chat would also ask before every call.

## From a view: `POST /api/m/media/run`

A view makes the same calls with `POST /api/m/media/run` and a body of `{tool, input}`. The Assets page's
**Variations** uses it. It runs the tool's own code, so the estimate, the limits and approval card, the call and the
ledger are the same as for the agent. Only this module's `media_*` tools are accepted; any other name, or an input
that isn't an object, is a 400 and reaches nothing. A tool's own refusal is a 422 carrying its message. The call runs
on a context detached from the request, so a page that goes away mid-call doesn't cut it off into an unknown outcome.

## The estimate, free: `POST /api/m/media/estimate`

`{tool, input}` for any generation tool returns its pre-call estimate without calling the suite's paid tool, recording
anything or showing a card. It runs the tool's own plan (the same narrowing of the input, the same `estimate.go`
tables; for `openrouter` the same free `design_models` read), then the gate's check against today's spend:

```json
{"tool":"media_image_generate","suite_tool":"design_generate","provider":"retro-diffusion","model":"rd_fast__default",
 "estimate_usd":0.03,"basis":"Retro Diffusion table price for rd_fast__default","spend_today_usd":0.11,
 "per_call_limit_usd":10,"daily_limit_usd":25,"remaining_today_usd":24.89,"would_ask":false,
 "line":"Estimated $0.03 · today $0.11 of $25.00"}
```

`would_ask` says whether the call would be held for the owner, and `why` which limit. `missing` names required inputs
the input lacks (the call itself would be refused). An unknown tool, `media_spend`, or an input that isn't an object
is a 400; a plan's own refusal (an `op` `media_image_edit` doesn't know) is a 422. The Create view calls it as the
owner types.

## Media Kits

A Kit is a project's versioned style bible. The design suite owns it (`design_kit_*`; shared-services
`design-suite/docs/KIT.md`). Studio never edits a Kit and stores nothing of one beyond its slug (on the project, in
the projects module) and the ref a call was pinned to (on the ledger row).

- **Which Kit.** The call's `kit` input when it has one (`none` for no Kit); otherwise the Kit of the call's project
  (`projects.current` / `projects.get` return it as `kit`).
- **Which tools.** `design_generate`, `design_edit` with op `edit`, and `audio_tts`. `audio_sfx`, `audio_music` and
  `design_vectorize` take no kit, so it is never sent to them and the Kit is not read for them. A Kit named for a
  local edit op (`remove_bg`, `upscale`) is refused. The project's Kit is not applied to those ops.
- **Resolved once, pinned.** Before the estimate, the module reads the Kit with `design_kit_get` (a free read) and
  sends `kit=<slug>@<n>`, so the estimate and the run use the same version. `identity`, `variant`, `framing` and
  `character` are checked against that version and passed through. When the Kit cannot be read (unknown, no such
  version, the design suite away), or names no such id, the call is refused before anything is estimated against
  the day or sent. The Kit is never silently dropped. `identity` and the other ids given without a Kit are refused too.
- **The estimate prices what will run.** The suite fills what the caller left out from the Kit, and the module fills
  the same values into the call's arguments first. For images, that is `provider`, `model`, `size`, `quality` and `seed`
  from `image_defaults` (`design_edit` takes only `provider`, `model` and `quality`). For voice, it is `provider`,
  `voice`, `model` and the settings (`speed`, `instructions`, `lang`, `stability`, `style`) of the `voice_cast` entry
  for `character`. Explicit arguments win, as in the suite. Without either, Studio's defaults stand. The estimate, the
  gate, the approval card and the ledger then work as for any call.
- **Recorded.** The ledger row's `kit` column and the result's `kit` carry the pinned ref; the summary ends
  `· kit <slug>@<n>`. `POST /estimate` returns `kit` too.

Commands for the projects module and the pages (hidden): `media.kits` `{include_archived?}` answers
`design_kit_list`'s `{kits}` (without the store's path), and `media.kit_get` `{slug}` answers a summary of the
version: `ref`, `slug`, `version`, `title`, `versions`, the `identities`, `variants`, `framing` and `voice_cast`
ids, and `image_defaults`. The summary never includes the Kit's text. `GET /kit?slug=` answers the same summary for Create.

### The owner's pick: `POST /kit_pick`

When the person picks among the images one call made under a Kit, the page records it with
`{call_id, shown, picked, reason, blind, identity?, variant?}`. The module makes **one** `design_kit_pick` call
with:

- `kit`: the ref the call was pinned to, or the project's Kit when the call had none;
- `shown`: the candidates in the order shown (default: the call's assets);
- `picked`, `reason` and `blind` as given (`blind` defaults to false: Create shows the provider);
- `by`: the signed-in person's username, from the identity session;
- `source_ref`: `studio.media.call:<call id>`;
- `context`: `{identity, variant, job_id}`.

It is a page route only: no tool or command makes a pick, so no agent or model judge can. A request without a
signed-in person (an API key, auth off) or from a delegate actor is refused with a 403. The call must be a finished
design call whose candidates include everything in `shown` (two or more). `picked` must be a non-empty subset of
`shown`, `reason` must not be empty, and the call's project must have a Kit. Every refusal comes before the suite
is asked. The pick costs nothing and writes nothing to the ledger.

## The spend rules

1. **Estimate.** Neither suite has a dry run. A suite works out its estimate only when the job is submitted. So
   before each call the module estimates from tables in `estimate.go`, copied from the suites' own `estimate()`
   code (shared-services at 4d344fe). Where a suite would use a middling fallback for a model it doesn't know,
   the module uses the highest price in that provider's table. A provider with no table is charged $0.25 per
   unit. For `openrouter`, the module asks `design_models` (a free read) for that model's `estimate_usd`, which
   is the suite's own figure. Local operations (Kokoro voice, vectorize, remove_bg, upscale) and
   `codex-imagegen` (a subscription) cost $0.
2. **Check.** A paid call goes ahead without asking when its estimate is at most `per_call_limit_usd` **and**
   today's spend plus the estimate is at most `daily_limit_usd`. Otherwise the owner sees a blocking approval card
   showing the tool, the request, the estimate, today's spend and both limits. If they approve, the call runs. A
   denial, or no answer before the timeout, records the call as `denied` and returns a refusal. The suite is not
   called. A free call is never held.
3. **Call** the suite tool, then poll `<suite>_job_get` until the job finishes or `wait_seconds` runs out.
4. **Record** the cost the suite reports (`cost_usd`). The note from the first asset's manifest says whether
   that figure is billed or computed (OpenRouter, PixelLab, Retro Diffusion, OpenAI token usage), or is a
   table estimate (ElevenLabs, Gemini, Lyria, Google, Recraft). Estimates are flagged `cost_is_estimate`.
5. **Return** the suite's result with `cost_usd`, `cost_is_estimate`, `spend_today_usd`, `daily_limit_usd` and
   a `cost` line, for example `Cost $0.04 (today $1.20 of $25.00)`. Then publish `media.changed`.

**Today's spend** covers the day as `day_timezone` defines it. Finished calls count at their reported cost
(their estimate if the suite reported none). Calls still running, and calls whose outcome is unknown, count at their
estimate. Denied and failed calls count nothing. The check and the in-flight row it adds happen as one step under a lock, so calls made side by
side can't all slip under the cap.

**Failures.** When no Warden token could be minted for the suite (README, "Suite tokens (Warden)"), the call is
refused before anything is sent and the row is `failed` at $0. A suite refusal or a failed job marks the row `failed` (the suites log no charge for those). A
suite that can't be reached at all (the session never opened, so nothing was sent) marks it `failed` too, at $0. A
request that broke after it was sent (a dropped connection, a transport error, timed out, cancelled) marks it
`unknown`: the suite may
have run it, so it keeps counting at its estimate. A row is never left
approved after its call has failed. If a job is still running when the tool stops waiting, the tool returns
`status: running` with the `job_id`. The row stays in flight, at its estimate, until the module's background check
(every 30 s) reads the job's outcome. If a row was cut off before the suite answered (the app stopped mid-call), it
is marked `unknown` and counts at its estimate.

## Projects and tags

Every call is recorded under a project and with tags, so spend can be read per project and per bucket.

- **Which project.** The call's `project` when it has one (`""` or `none`: no project). Without one, the current
  project: the module runs the projects module's `projects.current` command. When the projects module isn't
  mounted, fails or doesn't answer within 2 s, the call has no project and goes ahead: a project never blocks a
  generation. An explicit project is looked up with `projects.get` for its name and tags; one the projects module
  says doesn't exist is refused before anything is estimated against the day or sent (a typo, not a reason to
  record spend under a slug nobody has). If the lookup itself fails, the slug is recorded as given.
- **Which tags.** The project's tags, then the call's own, each made a tag (lower case, dashes) and kept once, at
  most 20. They are copied onto the row at call time, so a later change to the project leaves history as it was.
- **The result** carries `project`, `project_name` and `tags`, and the cost line names the project:
  `Cost $0.03 · Glitch / Channel 404 (today $0.20 of $25.00)`. Today and the limit are the whole day's; the limits
  are not per project.

**Reading it back.** `media_spend`, `GET /spend` and the hidden command `media.spend` (for the projects module)
take the same filters and return the same summary:

| Filter | |
|---|---|
| `since` | `today` (default), `all`, a date (`2026-11-30`, its start in `day_timezone`), an RFC 3339 time, or an age: `7d` (today and the six days before), `12h` |
| `project` | a slug, or `none` for calls made under no project |
| `tag` | one tag |
| `asset` | `<suite>/<asset id>`: the calls that made it (the command and the route; the projects module asks with it) |

The summary keeps today's spend and the limits (always the whole day) and adds `filter`, `period_usd`,
`period_calls`, `by_provider`, `by_project` (key `""` is no project), `by_tag` (a call with two tags counts under
each; untagged calls are not listed) over the period and filters, `assets` (what the matching finished calls made,
when the filter names a project or an asset), and `recent` (the latest calls of the project or tag, any period).
`GET /spend` takes `limit` (default 50) and answers 400 to a filter it can't read. The Spend view has period,
project and tag pickers and **By project** and **By tag** sections; project names come from the projects module's
`GET /api/m/projects/list` when the app has it.

## Settings

All of these are owner-only. The agent can't change its own limits or redirect the calls.

Every request to a suite carries its Warden token (audience `design-suite` or `audio-suite`) when
`STUDIO_WARDEN_URL` and `STUDIO_WARDEN_CREDENTIAL` are set in the app's environment; see the README, "Suite tokens
(Warden)". Unset, none is sent.

| Key | Default | |
|---|---|---|
| `design_url` | `http://127.0.0.1:8110/design-suite` | Design suite MCP endpoint |
| `audio_url` | `http://127.0.0.1:8112/audio-suite` | Audio suite MCP endpoint |
| `per_call_limit_usd` | `10` | Whole dollars |
| `daily_limit_usd` | `25` | Whole dollars |
| `day_timezone` | `UTC` | IANA name; its midnight starts a new spend day |

## Store

`<data>/modules/media/media.db`, with one table, `calls` (the ledger): id, created_at (UTC), day (in
`day_timezone`), suite, tool, provider, model, a short request summary, estimate_usd, actual_usd, cost_note,
status (`approved_auto`, `approved_by_owner`, `denied`, `done`, `failed`, `unknown`), asset_ids, card_id, job_id, error,
project (slug, `''` for none), tags (a JSON array) and kit (the Kit ref the call was pinned to, `''` for none).
Migration `0002_project_tags.sql` added project and tags, `0003_kit.sql` added kit; rows from before keep `''` and no tags.
It is in `deploy.yaml`'s preflight backups.

## Limits of what it knows

- ElevenLabs bills in plan credits. The suite's dollar figures for it are rough estimates, and so are the
  module's.
- A submit that broke mid-request may or may not have run. It is recorded as `unknown` and counted at its
  estimate, so the day may be over-counted, never under-counted.
- The suites keep their own budget logs and optional daily caps. Those are separate from this ledger.
