# The library

- The index holds the design suite's and the audio suite's assets, synced at start, every `sync_minutes` (10 by default) and when the Assets view's Sync now asks. A just-made asset may take until the next sync to show; `assets_search` says when a suite is behind.
- Ids: `ast_...` design suite, `aas_...` audio suite. Video (`vas_...`) is not indexed: say so when asked.
- An asset the suite no longer lists is marked missing and kept, so lineage still names it. `include_missing` shows them in a search.
- Cost on an asset is the suite's: billed for openrouter, retro-diffusion, pixellab and openai-api token usage; a table estimate for elevenlabs, gemini, lyria, google-api and recraft. Some assets have no cost recorded (imports, local tools).
- Variations exist only for design rasters made by `design_generate` with a prompt and a recorded provider. Edits, imports and conversions have none; `assets_get` says why.
- Files open in the Viewer only when they sit inside the suite's home on this host.
