# Studio: a short guide

Studio is where images, sound, voice and music get made, kept and reviewed, with an agent beside you that
knows which window is in front. Open anything from the menu or the command palette (Ctrl+K / Win+K).

## The windows

| Window | What it is for |
|---|---|
| **Create** | Make an image, a sound effect, a voice line or music. Pick the provider and settings; the estimate shows before you press Generate. The result appears in place, with *Open in Viewer*, *Show in Assets* and *Again*; recent creations are on the side. |
| **Assets** | Everything the design and audio suites have made: search, filter, see the prompt, provider, cost and lineage (what it was made from, and what was made from it). *Variations* re-runs an image's request; *Add to project…* files it. |
| **Projects** | What the work is for (a series, a game, a set of assets). The current project and its tags are recorded on every generation, so spend shows per project and per tag. *Related* holds references to anything else in the system: Tesseract records, Align proposals, notes, other projects. |
| **Media spend** | Today's spend against the daily limit, by provider, project and tag, and each call with its cost and whether that cost was reported or estimated. |
| **Component Workbench** | Any Surface component on its own, live in the theme: palette, light or dark, type style, width (390 / 768 / 1280, at 100% or fit), and two looks side by side. Mark what you see, discuss it with the agent, export the feedback as a note. |
| **Viewer** | Open a file to look at it and mark it, including timed marks on audio and video. |

The rest of the desk (chat, files, notes, drafts, diagrams, Align, trackers, terminal, browser) is Surface's.

## Spending

Paid generation goes one way: through Studio's media tools, whether you press Generate or the agent makes it.

- A call runs without asking while it is at most **$10** and the day stays at most **$25**. Above either, an
  approval card asks you first, with the estimate; decline and nothing is sent or spent.
- Every result says what it cost, e.g. *Cost $0.03 · Glitch (today $0.20 of $25.00)*.
- A cost marked *estimate* is the suite's table price (ElevenLabs, Lyria and others); *reported* is the
  provider's own bill. A call cut off after it was sent counts at its estimate, so the day is never undercounted.
- The limits and the time zone of "today" are in Settings → Media (owner only).

## The agent

The agent panel takes the role of the window in front:

- **Create:** a creative producer. It writes prompts, picks providers, quotes the cost first (`media_estimate`)
  and makes things when you ask.
- **Assets:** a curator. It finds and explains assets, opens them for marking, and proposes variations with
  the cost stated.
- **Component Workbench:** a design reviewer. It reads the component's source, marks precise spots and
  suggests changes. It never edits files.

It knows the current project and records its work under it. Ask it to link related things to a project
("link this Align proposal to the Glitch project").

## Projects and tags

- Create a project in **Projects** (name, description, tags), then make it current there or in Create's header.
- Tags are buckets that cut across projects: `sandbox`, `homebrew`, `game-dev`, `the-city`, `assets`…
  A generation carries its project's tags plus any you add in Create.
- A project can be cited as `studio.project:<slug>`. Inside Studio it shows as a chip; the agent resolves it
  with `cite_resolve`.

## What Studio does not do yet

- Video and 3D generation. Video waits for the video suite's source to be in a repository; 3D needs a
  credits-to-dollars rule.
- Proposing Workbench changes to Surface as pull requests.
- Stage (agent-driven prototypes and demo recordings): it will be planned before it is built.
