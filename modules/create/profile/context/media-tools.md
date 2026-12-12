# The media tools

All paid generation in Studio goes through these tools (modules/media). Inputs use the suites' own field names.

| Tool | Makes | Key inputs |
|---|---|---|
| `media_image_generate` | images (design_generate) | `prompt`, `provider`, `model`, `size`, `n` (1-4), `transparent`, `quality` (openai-api), `output` (recraft), `style`, `seed` |
| `media_image_edit` | an edit of a design asset | `asset_id`, `op` (`edit` paid, with `prompt` and optional `mask_asset_id`; `remove_bg` and `upscale` local and free) |
| `media_vectorize` | SVG from a raster | `asset_id`, `method` (`vtracer` colour, `potrace` silhouette); free |
| `media_voice` | speech (audio_tts) | `text`, `provider`, `voice`, `model`, `speed`, `instructions` (openai), `stability` and `style` (elevenlabs) |
| `media_sfx` | sound effects (audio_sfx) | `prompt`, `duration_s` (0.5-30), `loop`, `variations` (1-4), `prompt_influence` |
| `media_music` | music (audio_music) | `prompt`, `provider` (`elevenlabs` or `lyria`), `seconds`, `vocals`, `model` |
| `media_spend` | nothing: today's spend, the limits, spend by provider, recent calls | `limit` |

`media_image_generate`, `media_image_edit` (op `edit`) and `media_voice` use the project's media Kit (its style bible in the design suite) when it has one: `projects_get` shows it as `kit_info`. Name `identity`, `variant` and `framing` (images) or `character` (voice) from it. The Kit's image defaults or the character's cast voice fill the provider, model, size and voice you leave out, and the estimate prices them. Pass `kit` to use another Kit, or `"none"` for no Kit. Only the owner records picks among candidates, at the page; you never pick.

Every generation tool also takes `timeout_seconds` (how long to wait for the owner's answer on an approval card; 600 by default) and `wait_seconds` (how long to wait for the suite's job; 300 by default).

## Defaults when a field is left out

- Image: provider `codex-imagegen`, size `1024x1024`, `n` 1.
- Voice: provider `kokoro` (voice `af_heart`).
- Music: provider `elevenlabs`; 60 s when `seconds` is not set.
- Sound effects are always ElevenLabs.

## The spend rules

1. **Estimate.** Before each call the module estimates the cost from price tables copied from the suites. For openrouter it asks `design_models` (a free read) for that model's figure. An unknown provider is charged a high $0.25 per unit.
2. **Check.** The call runs without asking when the estimate is at most `per_call_limit_usd` and today's spend plus the estimate is at most `daily_limit_usd` (by default $10 and $25). Otherwise the owner gets a blocking approval card. A free call is never held.
3. **Call and wait** for the suite's job.
4. **Record** the cost the suite reports. Some figures are billed (openrouter, retro-diffusion, pixellab, openai-api token usage); others are table estimates (elevenlabs, gemini, lyria, google-api, recraft) and are flagged `cost_is_estimate`.
5. **Return** the result with `cost_usd`, `spend_today_usd`, `daily_limit_usd` and a `cost` line: `Cost $0.04 (today $1.20 of $25.00)`.

A denied call returns `status: denied` and "Cost $0.00, not run". A suite refusal or failed job costs nothing. A request cut off before the suite answered is recorded `unknown` and counts at its estimate. A job still running when the tool stops waiting returns `status: running` with its `job_id`; the ledger settles it later.

The day runs midnight to midnight in the owner's `day_timezone` (UTC by default).
