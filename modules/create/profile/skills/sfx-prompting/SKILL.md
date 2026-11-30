---
name: sfx-prompting
description: "Write a sound effect prompt for media_sfx and choose duration_s, loop and variations. Use for impacts, UI clicks, pickups, footsteps, whooshes, engines and ambience."
---
# Sound effect prompting

Sound effects are ElevenLabs only, about $0.02 per take (plan credits; a rough estimate), times `variations`.

## The prompt

Name the source, the material, the size, the distance, the character and the tail:

- "Small brass coin pickup, bright chime, very short, no reverb."
- "Heavy sci-fi blast door slam, metallic, low thud, short tail."
- "Soft UI click, plastic, close, dry."
- "Distant thunder roll over open plains, long low rumble."

Style words keep a set consistent ("retro 8-bit", "chunky arcade", "cinematic"). Use the same words for every sound in a set.

## Duration (`duration_s`, 0.5-30)

- UI clicks, pickups, hits: 0.5-1 s.
- Impacts, doors, short whooshes: 1-2 s.
- Explosions, risers, transitions: 2-5 s.
- Ambience and engine beds: 10-30 s with `loop: true`.

Left out, the model picks the length. Set it when the sound must fit a moment.

## Loop

`loop: true` asks for a seamless loop: engines, hums, wind, rain, room tone. Not for one-shots. A loop should be steady: avoid prompts with an attack or an ending ("starts", "fades out", "slam").

## Variations (1-4)

`variations` makes different takes of the same prompt; each costs a take. Use 2-3 when choosing the sound. For footsteps or shots that repeat in a game, make one good take and ask for cheap pitch and gain variants afterwards (the audio suite's `audio_variations` is free, but Studio has no media tool for it yet; mention it, do not call it).

## Prompt influence

`prompt_influence` (0-1) sets how literally the prompt is followed (unverified: the suite passes it to ElevenLabs as is). Higher is more literal; lower leaves room for variety.
