# Create (`create`)

An opinionated way to make an image, a sound effect, a voice line or a piece of music, without the agent. The
**Create** view (`create/studio`, in the apps menu) has a mode switch (Image, Sound effect, Voice, Music), the prompt
with a few quiet pickers under it, the estimate beside **Generate**, the result in place, and the recent creations at
the side (beneath, in a narrow window).

The module spends nothing and keeps no store. Everything that costs money goes through the media module; everything
the page shows of a result comes from the assets module.

## What each mode asks

| Mode | Media tool | Inputs |
|---|---|---|
| Image | `media_image_generate` | prompt; provider (from `design_providers`, available ones only, each with its cost model); the style (retro-diffusion: `rd_fast__default`, `rd_plus__default`, `rd_pro__default`, in `model`), the Google model, or an OpenRouter model (from `design_models`, with its estimate); size; images 1-4; transparent where the provider supports it; quality (openai-api); output (recraft) |
| Sound effect | `media_sfx` | prompt, length 0.5-30 s, loop |
| Voice | `media_voice` | text; provider (kokoro, free and local; elevenlabs; gemini; openai); voice (from `audio_voices` for that provider) |
| Music | `media_music` | prompt; provider (lyria or elevenlabs); the Lyria model, or the length for ElevenLabs (3-600 s); vocals |

The sizes and styles each image provider is offered are a table in `web/index.tsx`, from the design suite's provider
code (shared-services at 4d344fe): retro-diffusion up to 256 px, pixellab 32-256 px, the others the three OpenAI
aspects (for codex-imagegen and google-api the size is only a hint in the prompt). Lyria makes clips of its own length
(about 30 s): the suite does not pass `seconds` to it, so the page sends no length for Lyria.

## The flow

1. **Estimate.** About 400 ms after the last change the page posts `{tool, input}` to `POST /api/m/media/estimate`
   and shows "Estimated $0.03 · today $0.11 of $25.00". When the spend gate would ask the owner, it says "will ask
   you first" and which limit. The estimate is the media tool's own plan; it calls nothing paid.
2. **Generate** posts the same `{tool, input}` to `POST /api/m/media/run`. Over a limit, the media gate shows the
   approval card; the page shows a busy state with the elapsed time and waits.
3. **The result.** On `done` the page asks the assets module to sync (`POST /api/m/assets/sync`, so the new asset is
   in the index at once), reads each asset (`GET /api/m/assets/asset/{suite}/{id}`) and shows it: images through the
   file route, sound in an `<audio>` element, as the Assets view does. With it: the cost line, **Open in Viewer**
   (`POST /api/m/assets/open/{suite}/{id}`), **Show in Assets** (opens the `assets` view with
   `args.selected = "<suite>/<id>"`) and **Again** (the same request). A refusal, a denial or a job still running is
   said in place.
4. **Recent creations** are media's ledger (`GET /api/m/media/spend`, `recent`): tool, cost, status, time. A row that
   made something shows it on the stage. The list refreshes on `media.changed`.

**Project and tags.** The header has a **Project** picker (the projects module's `GET /api/m/projects/list`): it shows
the current project and sets it (`POST /api/m/projects/current`; **None** clears it), and follows a switch made
elsewhere (`projects.changed`). Beside it, an optional tags field (comma separated). Generate passes both in the
input (`project`, `""` for None, and `tags`), so the call is recorded under what this window shows even if another
window or the agent switches the current project meanwhile; **Again** repeats with the ones it was made with. Each
recent creation shows its project. Without a projects module the picker is not shown and calls carry no project.

**The project's Kit.** When the project in the header has a media Kit, the page reads it (media's
`GET /api/m/media/kit?slug=`). Image mode then shows `Kit <slug>@<n>` and offers an **Identity** and a **Variant**
from the Kit, sent as `identity` and `variant`. **Kit defaults** is on by default: provider, model, size and quality
are left out, so the media module fills them from the Kit's `image_defaults`. The estimate line prices that provider,
and the text under the pickers names it. With it off, the usual pickers come back and their values win. Voice mode
offers a **Character** from the Kit's cast. With one chosen, `character` is sent instead of provider and voice. A
Kit that cannot be read is said under the prompt. The estimate and the run then refuse with the reason, as media does.

**Your pick.** After a run of two or more images under a Kit, each image has a **Pick** switch. The page asks why
(required), and **Record pick** posts `{call_id, shown, picked, reason, blind: false, identity, variant}` to media's
`POST /api/m/media/kit_pick`. The media module records it in the Kit's taste log with one `design_kit_pick`, by the
signed-in person. It is not blind, because the page shows each image's provider. No agent can make a pick.

Opening the view with `args.asset = "<suite>/<id>"` shows that asset on the stage. The window reports
`ref: create:<mode>` and, as `selection`, the assets it shows.

## Free reads

The page reads what the suites offer through this module's routes, which call the suites' free tools only:

| Route | Suite tool |
|---|---|
| `GET /api/m/create/options` | `design_providers` and `audio_providers`: the available providers per kind, with their cost models; unavailable ones are listed apart with the reason. A suite that is down is reported and the other still answers. |
| `GET /api/m/create/models?provider=openrouter` | `design_models` (openrouter only), with each model's `estimate_usd` |
| `GET /api/m/create/voices?provider=` | `audio_voices`, normalised to one list. ElevenLabs answers with the account's voices; Kokoro with a list of names; Gemini and OpenAI with a line of prose, from which the names are read (Gemini's names only 8 of its 30 voices). |

The client (`suite.go`) refuses any tool but those four, so no path through this module reaches a paid tool. Reads
are cached for five minutes per endpoint, tool and arguments; failures are not cached.

## Settings

Both owner-only. The reads carry the suite's Warden token (`design-suite`, `audio-suite`) when `STUDIO_WARDEN_URL`
and `STUDIO_WARDEN_CREDENTIAL` are set (README, "Suite tokens (Warden)").

| Key | Default | |
|---|---|---|
| `design_url` | `http://127.0.0.1:8110/design-suite` | Design suite MCP endpoint, for the free reads. Generation uses the media module's own. |
| `audio_url` | `http://127.0.0.1:8112/audio-suite` | Audio suite MCP endpoint, for the free reads |

## The agent profile

`profile/` is the **creative producer**, who the app's agent is while the Create window is in front: it never
reaches a suite except through the media tools, always states the cost line, and explains the approval card rather
than asking again. Its context has the media tools and the providers with their cost models; its skills are prompting
guides per medium (`image-prompting`, `sfx-prompting`, `voice-casting`, `music-briefs`). It is embedded with
`//go:embed all:profile` and `module.ProfileFS`; `modules/profiles_test.go` loads it as the app does.
