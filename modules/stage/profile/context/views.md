# Studio's views

The views of the disposable Studio a run records (GET /api/app of a Stage-started instance, Studio with Surface
0.27.8). `open` takes the id. A disposable instance starts with an empty desk, no projects, no notes, no agent, and the
media endpoints dead; the assets library and Create's estimates read the real design and audio suites (free reads), so
they show real content when the suites are up.

| id | title | what is in it |
|---|---|---|
| `create` | Create | Make an image, a sound effect, a voice line or music: tabs Image, Sound effect, Voice, Music; a brief field ("What to make: subject, style, framing" for images; "The sound: material, size, distance, tail" for sound), provider, style and size, the estimate line ("Estimated $0.03 · today …"), Generate (never click it), Recent creations |
| `assets` | Assets | The library of what the design and audio suites made: search, filters, an asset with its provenance and lineage |
| `projects` | Projects | Projects and tags: a list with search ("Search projects") and a tag filter, New project; a project's detail with Set as current, Archive, Description, Tags ("Add a tag"), Spend, Assets, Related. At 390 the detail replaces the list ("Back to the projects") |
| `media` | Media spend | Spend today and by call against the owner's limits |
| `bench` | Component Workbench | A Surface gallery specimen in any palette, mode, type style and viewport, with marks |
| `stage` | Stage | This module: scenarios, scripts and recordings (a disposable instance does not record) |
| `notes` | Notes | Markdown notes |
| `drafts` | Drafts | Drafts of documents |
| `diagram` | Diagram | Diagrams |
| `files` | Files | The instance's own files (its throwaway home) |
| `viewer` | Viewer | A picture, video or recording with marks (opened on a file) |
| `align` | Align | Proposals and decisions |
| `trackers` | Trackers | Trackers |
| `builder` | Builder | Builder |
| `workflows` | Workflows | Workflows |
| `workbench` | Agent Workbench | The agent's workbench |
| `chat` | Agent chat | Agent seats (none in a disposable instance) |
| `surface.gallery` | Components | Surface's component gallery |
| `surface.settings` | Settings | App settings |
| `surface.layouts` | Layouts | Saved layouts |
| `surface.marks` | Marks | Every open mark |
| `surface.activity` | Activity | What happened on the desk |
| `surface.context` | Context | What the agent is told |
| `surface.requests` | Requests | Requests |
| `surface.workflows` | Workflows | Surface's workflows view |

Refused by Stage: `terminal` (a shell runs as the host's user) and `browser` (websites).

## Seeding data (api steps)

- A project: `{"op": "api", "method": "POST", "path": "/api/m/projects/projects", "body": {"name": "Channel 404", "description": "…", "tags": ["video"]}}` (the slug is made from the name: `channel-404`).
- The current project: `POST /api/m/projects/current` with `{"slug": "channel-404"}`.
