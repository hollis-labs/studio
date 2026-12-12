# Stage (`stage`)

Scripted demos of Studio itself. A **scenario** is a short list of steps (open a view, click, type, caption, point at
something). **Run** starts a disposable, isolated Studio, plays the steps in headless Chrome at 1280×800 or 390×844,
and records an MP4 and `steps.json` with the time of each step. The recording lands in Stage's library and opens in
the Viewer for timed marks. The agent writes and runs scenarios as the **director** profile.

Not in v0: arbitrary websites, anyone's signed-in session, watching a run live, voice-over or captions from the suites.

## The view

**Stage** (`stage/main`, in the apps menu):

- the scenarios (with their width and step count), the built-in **examples** ("Tour of Create" at 1280, "Projects on
  a phone" at 390; shown to **Duplicate**, never inserted on their own) and **All recordings**;
- a scenario's **Script**: title, description, size (1280 or 390), and the steps as an editable JSON block, checked as
  you type (`POST /validate`: each bad step and field named, or the step count and an estimate of the length), with
  the step reference beside it (below it, folded, in a narrow window). **Save**, **Run** (saves first), duplicate,
  delete;
- its **Recordings**: each run with its status (queued; running with the seconds so far; done, failed, cancelled),
  **Cancel** while it is queued or running; the selected run's video (a `<video>` element, as Assets plays one), its
  steps at their times (a click seeks the video), the error, **Open in Viewer** and **Download**.

At a narrow width one pane shows at a time (the list, a scenario, a run), with Back. The window reports `kind: data`
and `ref: stage:scenarios`, `stage:scenario:<id>` or `stage:run:<id>`; its args are `{scenario, run}`.

## Steps

A JSON array of at most 60 objects, each an `op` and that op's fields only. Validation is strict: an unknown op or
field, a missing field, a value out of range or a refused api path is an error naming the step and the field.

| op | fields | |
|---|---|---|
| `open` | `view`, `args?` | open a view by id as the desk does (`POST /api/desk/actions`), focus it, wait for it to draw |
| `click` | one of `text`, `label`, `selector` | the pointer travels to the target, then real mouse events |
| `type` | one of `label`, `selector`; `text` (≤ 500) | click the field, select what it holds, type a character at a time |
| `key` | `key` | a printable character or Enter, Escape, Tab, Backspace, Delete, Space, the arrows, Home, End, PageUp, PageDown, with Control/Shift/Alt/Meta first |
| `wait` | `ms` ≤ 10000 | |
| `wait_text` | `text`, `timeout_ms?` ≤ 15000 | |
| `caption` | `text` ≤ 200, `ms` 500–10000 | a caption bar for the recording; it does not hold the steps |
| `point` | one of `text`, `label` | a ring around the target for 1.2 s |
| `scroll` | `to`: `top`/`bottom`, or `text` | |
| `api` | `method` GET/POST/PUT, `path` `/api/…`, `body?` | seeds data in the disposable instance only |

Targets are found by visible text (exact, then ignoring case, then containing it; the smallest such element, inside a
button or field when there is one), by accessible label (`aria-label`, `placeholder`, `title`, `alt`, a `<label>`),
or by CSS selector as a last resort; polled for up to 10 s, scrolled into view, and refused when something covers
them. Each step has a timeout. `terminal` and `browser` cannot be opened. An api step may not reach
`/api/m/media/run`, write under `/api/m/media/`, change `/api/settings`, reach `/api/m/stage`, `/api/m/terminal`
or `/api/m/browser`, or reach sign-in and accounts (`/api/login`, `/api/logout`, `/api/identity/…` and the other
identity routes: a sign-out would put the sign-in in the recording). The overlay (captions, the pointer, rings) is an element injected into the recorded page for
the recording; it takes no pointer events and is not part of Studio's interface (`page.js`).

## How a run plays

One run at a time; the others queue. A run:

1. makes a throwaway root, `os.MkdirTemp("", "studio-stage-<run>-")`, kept in the run row while it plays;
2. starts **this binary** (`os.Executable()`) as the disposable instance, in its own process group, with
   `HOME=<root>/home`, `STUDIO_DATA_DIR=<root>/data`, `XDG_*` under that home, its own free `STUDIO_ADDR`, and the
   inherited `STUDIO_*` (including the suites' `STUDIO_WARDEN_URL` and `STUDIO_WARDEN_CREDENTIAL`), `SURFACE_*`,
   `WARDENTOKEN*`, `TETHERLINK_*` and `XDG_*` variables dropped, so the installed agent config (`~/.config/studio`)
   and the live Warden credential are never read; `STUDIO_STAGE_DISPOSABLE=1` makes its own Stage refuse to record;
3. waits for `/healthz` (60 s) and signs in (Studio runs with `auth: identity`), as Substrate's offline bootstrap does
   and with the instance's own env and data dir: `GET /api/setup` must say setup is open (a binary from before
   sign-in has no such route and fails here, clearly); the owner `stage` from `<exe> identity setup` with a random
   password on stdin (kept in memory only); an API key from `<exe> identity key create --scope studio.read --scope
   studio.use --out <root>/auth/key`; a session from `POST /api/login`. Each command runs in its own process group
   and is stopped after 30 s, so a binary that does not know it never hangs a run. The key is the bearer of every
   call the runner makes (the settings, the desk, api steps), so a scenario's api steps hold Studio's everyday scopes,
   not the owner's admin; neither the password nor the key is logged, and both go with the root;
4. before any step, sets `media.design_url` and `media.audio_url` to
   `http://127.0.0.1:1/…` (a closed port: nothing can be generated or spent), `chat.url` to a stand-in seat host in
   this process with no seats and `chat.key_file` to empty (its default is a real token's path outside HOME), and
   `browser.home` to empty, as the owner's page would (`Origin` set); reads them back and stops if media's are not the
   dead ones. Assets and Create keep their defaults: their free reads of the real suites make a demo show real
   content (`assets.*_home` point at the real suite homes when they exist);
5. starts Chrome (`chrome_path`; `--headless=new --no-sandbox --disable-gpu --disable-dev-shm-usage`, a throwaway
   `--user-data-dir` and HOME under the root, `--remote-debugging-port=0`, the port read from `DevToolsActivePort`)
   in its own process group;
6. clears the instance's desk, sets the session cookie in Chrome (`Network.setCookie`, before the page loads), loads
   the page and waits for the desk (Surface's `[data-layout]` root); a page that shows its sign-in fails the run before
   anything is recorded. Then it starts `Page.startScreencast` (JPEG, quality 80, the viewport's size, every
   frame, each acked at once) and plays the steps; a failed step ends the run and keeps the recording so far;
7. holds the last frame (and any caption still showing) for a second, finishes the MP4, writes the poster and
   `steps.json`;
8. stops Chrome's group and the instance's group (SIGTERM, then SIGKILL after a grace, then SIGKILL again for any
   helper that outlived the leader), and deletes the throwaway root (only a directory directly inside the temp root
   whose name starts `studio-stage-`); the processes also carry a parent-death signal, so a crash of Studio takes them
   with it, and the next start fails the run that was playing and deletes its root;
9. records the row (`done`, `failed` or `cancelled`, the error, the length) and publishes `stage.changed`.

A run is cut at 5 minutes. **Cancel** (`POST /run/{id}/cancel`) cancels a queued run at once, or ends the playing one
and keeps its recording.

### The CDP client

`cdp.go` is a small Chrome DevTools Protocol client over `github.com/coder/websocket` (already in the module graph,
used by Surface): commands matched to answers by id, events to one listener, acks sent without waiting. Stage needs
about a dozen methods (`Page`, `Runtime.evaluate`, `Input`, `Emulation`), so a page of code beats chromedp and its
dependency tree, and keeps the process handling (own group, throwaway profile, kill by group) in Stage's hands.

### Frame timing

The screencast sends a frame when the page changes and none while it is still, at irregular intervals. Each frame is
placed on the recording's clock by Chrome's own timestamp, pinned to the first frame's arrival (so the WebSocket's
jitter does not move it). The pacer turns them into a constant 30 fps: output frame k (time k/30 s) is the newest frame
that came at or before it, written to ffmpeg's stdin (`image2pipe`, MJPEG) as many times as there are output frames
until the next one; the last frame is held to the end. ffmpeg encodes H.264, `yuv420p` (TV range), the viewport's size
(even), `-r 30`, `+faststart`. The video's clock starts at the first frame; each step's `t_ms` in `steps.json` is on
the same clock. The poster is the first frame after the first visible step that is not a flat colour, as PNG.

## Files and retention

Recordings are files in Studio's data directory, not in the database: `<data>/modules/stage/runs/<run id>/`
(`video.mp4`, `steps.json`, `poster.png`). `keep_runs` (default 50) keeps that many finished runs; after each run the
oldest beyond it are deleted, rows and directories, only inside the runs directory (a run directory that is a symlink
is left alone). Queued and running runs are never pruned.

`GET /run/{id}/{video|steps|poster}` serves only those three names inside that run's directory, after
`EvalSymlinks` containment (the file inside the run's directory, the directory inside the runs directory), as a
regular file, with Range support (`http.ServeContent`), its type and `nosniff`; `?download=1` saves it.

**Open in Viewer** is interim, as in Assets: the Viewer opens a file in one of Files' places, and the only place Studio
can count on is `home`, so the video is opened as a path relative to the home directory with `viewer.open`; a data
directory outside the home is refused with a clear error. It becomes a place of Stage's own when Surface has declared
places.

## Routes

Under `/api/m/stage/`: `GET scenarios` (and the examples), `GET scenario/{id}`, `POST scenarios` (create, or update
with `id`), `DELETE scenario/{id}`, `POST validate`, `POST run` (`{scenario_id}` or inline `{title, width, steps}`),
`POST run/{id}/cancel`, `POST run/{id}/open`, `GET runs?scenario=&limit=`, `GET run/{id}` (with the steps report),
`GET run/{id}/{video|steps|poster}`.

## Tools

| Tool | Level | |
|---|---|---|
| `stage_scenarios` | read | the scenarios and examples; one in full by id |
| `stage_runs` | read | runs with status and error; one with its steps report |
| `stage_save` | write | create or update a scenario (title, description, width, steps), checked strictly |
| `stage_run` | act | record a saved scenario or inline steps; waits up to `wait_seconds` (default 120) and returns the run, else its id |
| `stage_open` | act | open a run's video in the Viewer |

## Settings

`stage.chrome_path` (empty: the first of `/usr/bin/google-chrome`, `/usr/bin/chromium`), `stage.ffmpeg_path`
(`ffmpeg` on PATH), `stage.keep_runs` (50). All the owner's.

## The director profile

`profile/`: `agent.md` (turn a brief into a 20 to 60 second scenario with a few captions, point at what matters; save,
run, read the report, fix failing steps; api steps only to seed; never record outside the disposable instance),
`context/views.md` (Studio's views by id, from `GET /api/app` of a disposable instance) and `context/steps.md` (the
vocabulary, the limits, how targets are found, timing).

## Store

`stage.db`: `scenarios` and `runs` (`migrations/0001_stage.sql`). Listed in `deploy.yaml`'s preflight.
