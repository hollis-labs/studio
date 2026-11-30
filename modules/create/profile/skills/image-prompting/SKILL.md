---
name: image-prompting
description: "Write an image prompt and choose the provider, model or style, size, n and transparency for media_image_generate: pixel art with retro-diffusion styles, icons with openai-api and transparent, illustrations. Use before making or suggesting an image."
---
# Image prompting

## Pick the provider by the job

- **Pixel art on a real grid (sprites, tiles, items):** `retro-diffusion`. The style goes in `model`, not `style`: `rd_fast__default` ($0.03) for drafts, `rd_plus__default` ($0.06, the default) for most finals, `rd_pro__default` ($0.18) for the best detail. Other style names exist after the `__` (unverified: only `__default` is used in the suite's code and docs). `pixellab` (about $0.02, 16-400 px) is the alternative.
- **Icons and UI pieces with a clean transparent background:** `openai-api` with `transparent: true` (the suite switches to gpt-image-1.5, which accepts transparency). `quality: low` for drafts, `medium` for finals.
- **Illustrations, concept art, covers:** `codex-imagegen` for a free draft, then `openai-api` (medium or high) or `openrouter` with a chosen model, or `google-api` for fast and cheap.
- **A real SVG:** generate a flat raster, then `media_vectorize` (free). `recraft` with `output: vector` makes SVG directly but was untested at 4d344fe.

A "pixel art style" prompt on a general model looks pixelated but is not on a grid. Use retro-diffusion or pixellab when the grid matters.

## Sizes

- retro-diffusion: small squares, 64x64 to 256x256 (most styles top out at 256 or 384). 32x32 or 64x64 for items and icons, 128x128 for characters, 256x256 for scenes or portraits.
- pixellab: 16 to 400 px a side; 64x64 is the tested size.
- openai-api: 1024x1024, 1024x1536 (portrait) or 1536x1024 (landscape) only.
- codex-imagegen ignores the size and returns about 1254 px.

Put the size in `size`, not only in the words.

## Prompt shape

One subject, then framing, then style, then constraints. Short and concrete.

1. Subject and pose: "a green slime monster, front view, smiling".
2. Framing: "centered, whole subject in frame, plain flat background" (a flat background makes remove_bg work).
3. Style: the medium and its limits: "16-bit pixel art, limited palette, dark outline" or "flat vector icon, 3 colours, thick rounded outline".
4. Constraints: "no text, no watermark".

For a set (a row of icons, a cast of sprites), keep one style line word for word and change only the subject.

## Iterate cheaply

- `n: 1` while finding the look; raise `n` (up to 4, cost times n) once the direction is right.
- Use a `seed` with retro-diffusion or pixellab to change the prompt without changing everything else.
- To change a finished image, use `media_image_edit` with `op: edit` and a short instruction ("make the apple green"), not a new generation. `remove_bg` and `upscale` are free.

## Do not

- Ask for words inside the image; models misspell them.
- Name living artists or trademarked characters.
