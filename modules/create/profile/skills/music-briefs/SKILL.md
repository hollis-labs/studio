---
name: music-briefs
description: "Write a music brief for media_music: genre, mood, tempo, instruments and structure, and choose provider, seconds and vocals. Use for beds, loops, stingers and trailer tracks."
---
# Music briefs

## Provider and length

- **Sketch:** `lyria` (Google). About 30 s clips, $0.04 with the default lyria-3-clip-preview ($0.08 for lyria-3-pro-preview or lyria-3.5). The suite does not pass `seconds` to Lyria; the length is the model's. Make two or three sketches to find the direction.
- **Final or a set length:** `elevenlabs`. 3-600 s at the length you ask; about $0.50 per minute (plan credits; rough). Always set `seconds`: left out, the estimate assumes 60 s.

Typical lengths: a stinger 3-5 s, a menu or level loop 30-120 s, a trailer 30-90 s, a background bed 60-180 s.

## The brief

Say, in this order:

1. Genre and references by style, not by artist: "lo-fi hip hop", "orchestral fantasy", "synthwave".
2. Mood and energy: "calm, hopeful", "tense, building".
3. Tempo: a bpm when it matters ("90 bpm").
4. Key instruments: "soft piano, warm pads, brushed drums".
5. Structure, with times for elevenlabs: "intro 8s, main theme, build at 30s, ends on a held chord".
6. Use: "seamless background loop for a menu", "3 s victory sting".

Example: "Calm synthwave, 90 bpm, warm analog pads and a soft arpeggio, no drums for the first 8 s, gentle build, ends on a held chord. Background music for a title screen."

## Vocals

Music is instrumental unless `vocals: true`. With vocals, describe the voice and the subject of the lyrics; do not paste copyrighted lyrics.

## Loops

Ask for an even energy and no ending when the track will loop. Making the seam seamless is the audio suite's `audio_loop`, which Studio has no media tool for yet; say so rather than calling it.

## Do not

- Name living artists or copyrighted songs.
- Spend on elevenlabs before the direction is agreed on a lyria sketch, unless the owner asks.
