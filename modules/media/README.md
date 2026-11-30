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
| `media_spend` | none: today's spend, the limits, spend by provider, recent calls | read |

Inputs use the suite tools' own field names (`prompt`, `provider`, `model`, `size`, `n`, `seconds`, `duration_s`,
...). The suite's `override_cap` is never passed on. Every generation tool also takes `timeout_seconds` (how long to
wait for the owner's answer when approval is needed: 600 by default, 3600 at most) and `wait_seconds` (how long to
wait for the suite's job: 300 by default, 1800 at most).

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

**Failures.** A suite refusal or a failed job marks the row `failed` (the suites log no charge for those). A
suite that can't be reached at all (the session never opened, so nothing was sent) marks it `failed` too, at $0. A
request that broke after it was sent (a dropped connection, a transport error, timed out, cancelled) marks it
`unknown`: the suite may
have run it, so it keeps counting at its estimate. A row is never left
approved after its call has failed. If a job is still running when the tool stops waiting, the tool returns
`status: running` with the `job_id`. The row stays in flight, at its estimate, until the module's background check
(every 30 s) reads the job's outcome. If a row was cut off before the suite answered (the app stopped mid-call), it
is marked `unknown` and counts at its estimate.

## Settings

All of these are owner-only. The agent can't change its own limits or redirect the calls.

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
status (`approved_auto`, `approved_by_owner`, `denied`, `done`, `failed`, `unknown`), asset_ids, card_id, job_id and error.
It is in `deploy.yaml`'s preflight backups.

## Limits of what it knows

- ElevenLabs bills in plan credits. The suite's dollar figures for it are rough estimates, and so are the
  module's.
- A submit that broke mid-request may or may not have run. It is recorded as `unknown` and counted at its
  estimate, so the day may be over-counted, never under-counted.
- The suites keep their own budget logs and optional daily caps. Those are separate from this ledger.
