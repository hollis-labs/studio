---
name: voice-casting
description: "Choose the provider, voice and settings for media_voice: kokoro for free drafts, elevenlabs for the best quality, gemini and openai with direction. Use when casting narration, character lines or UI voice."
---
# Voice casting

## Provider

| Use | Provider | Why |
|---|---|---|
| Drafts, timing, scratch reads, many final uses | `kokoro` | Free and local. |
| Final narration and characters | `elevenlabs` | Best quality; about $0.18 per 1,000 characters (rough). |
| Directed delivery, cheap | `gemini` | About $0.01 per 1,000 characters; direction in the text. |
| Directed delivery with an instruction | `openai` | About $0.015 per spoken minute; `instructions` sets tone. |

Draft with kokoro first. Move a line to elevenlabs once the words are settled, and say the cost (count the characters).

## Voices

- **kokoro:** the prefix says accent and gender: `a` American, `b` British; `f` female, `m` male. American: af_heart (default), af_bella, af_nicole, af_sarah, af_sky, am_adam, am_michael, am_fenrir, am_puck. British: bf_emma, bf_isabella, bm_george, bm_lewis. The full list comes from the voices read.
- **elevenlabs:** the account's voices, listed with accent, age and use case (the Create window's voice list, or `audio_voices`). Pass the id or the name. Default George.
- **gemini:** 30 prebuilt voices; Kore (default), Puck, Charon, Fenrir, Aoede, Leda, Orus, Zephyr and more.
- **openai:** alloy (default), ash, ballad, coral, echo, fable, nova, onyx, sage, shimmer, verse.

Keep a cast list per project (character, provider, voice, model, settings) so lines match across sessions.

## Delivery

- elevenlabs: `model` eleven_multilingual_v2 for narration (default), eleven_v3 for expressive acting, eleven_flash_v2_5 for cheap bulk lines. Lower `stability` (0-1) is more expressive; higher is steadier.
- gemini: write the direction into the text: "Say urgently: ...".
- openai: `instructions`: "calm, warm, slow, like a museum guide".
- Punctuation sets the pace: commas and ellipses for pauses, short sentences for urgency.

Spell out numbers, initials and odd names the way they should sound.
