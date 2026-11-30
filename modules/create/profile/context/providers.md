# Providers

Prices are the estimates the media module uses before a call (modules/media/estimate.go, copied from the suites at shared-services 4d344fe). The cost line on a result is what counts. Check availability with the Create window or `design_providers` / `audio_providers` (free reads).

## Images (design suite)

| Provider | Cost estimate | Good for |
|---|---|---|
| `codex-imagegen` | $0 (ChatGPT subscription) | Free drafts of anything. Slow (about a minute), one at a time, ignores the requested size (returns about 1254 px). |
| `retro-diffusion` | per image by style: `rd_fast` $0.03, `rd_plus` $0.06 (default), `rd_mini` $0.06, `rd_pro` $0.18 | Real pixel art on a grid. Style goes in `model` (e.g. `rd_fast__default`). Sizes 12-512 per the API, most styles top out at 256 or 384; stay at 256 or under. `transparent` removes the background. Takes a `seed`. |
| `pixellab` | about $0.02 per image (the suite logs the reported usage) | Pixel art on small canvases (16-400 px, e.g. 64x64), transparent backgrounds, takes a `seed`. |
| `openai-api` | per image by quality and size: low $0.011-0.016, medium $0.042-0.063, high $0.167-0.25 | Clean illustration and icons; the most reliable true transparency. Sizes 1024x1024, 1024x1536, 1536x1024. Default model gpt-image-2; `transparent: true` switches to gpt-image-1.5. The logged cost is computed from token usage. |
| `google-api` | $0.039 (gemini-2.5-flash-image), $0.134 (gemini-3-pro-image-preview) | Fast, cheap raster. No real transparency. |
| `openrouter` | the model's own figure from `design_models`; default $0.06 raster, $0.08 vector | Any image model OpenRouter offers (set `model`; default `google/gemini-3.1-flash-image`). Vector models return real SVG. Billed cost. |
| `recraft` | $0.08 vector, $0.04 raster (table) | Real SVG with `output: vector`. Untested: the account had no API credits at 4d344fe, so calls may fail. Only Recraft V3 sizes (1024x1024 and other large sizes; 256x256 is refused). |

## Voice (`media_voice`)

| Provider | Cost estimate | Notes |
|---|---|---|
| `kokoro` | free (local) | Good for drafts and many final uses. Voices like af_heart, af_bella, am_michael, bf_emma, bm_george (a/b American/British, f/m female/male). |
| `elevenlabs` | about $0.18 per 1,000 characters (plan credits; rough) | Best quality. Voices from the account (`audio_voices`). Models eleven_multilingual_v2 (default), eleven_flash_v2_5 (fast, cheaper), eleven_v3 (most expressive). |
| `gemini` | about $0.01 per 1,000 characters | 30 prebuilt voices (Kore default, Puck, Charon, Fenrir, Aoede...). Direct delivery in the text ("Say cheerfully: ..."). |
| `openai` | about $0.015 per spoken minute (about 900 characters) | Voices alloy (default), ash, ballad, coral, echo, fable, nova, onyx, sage, shimmer, verse. `instructions` sets delivery. |

## Sound effects (`media_sfx`)

ElevenLabs only: about $0.02 per take (plan credits; rough), times `variations` (1-4). 0.5-30 s, loopable.

## Music (`media_music`)

| Provider | Cost estimate | Notes |
|---|---|---|
| `elevenlabs` | about $0.50 per minute (plan credits; rough); 60 s assumed when `seconds` is unset | Full tracks of 3-600 s at the length asked; follows structure words. |
| `lyria` | $0.04 per clip (lyria-3-clip-preview, default), $0.08 (lyria-3-pro-preview, lyria-3.5) | Google; about 30 s clips (the clip model; the length of the other two is unverified); cheap sketches. The suite does not pass `seconds` to Lyria, so the length is the model's. |

Both are instrumental unless `vocals: true`.
