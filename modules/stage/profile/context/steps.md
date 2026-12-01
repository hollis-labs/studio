# Stage steps

A scenario is a title, a description, a width (1280: a desktop, 1280×800; 390: a phone, 390×844) and a JSON array of
steps. Each step is an object with an `op` and that op's fields, nothing else: an unknown op or field, a missing field
or a value out of range is an error, named by step and field. At most 60 steps.

| op | fields | what it does | timeout |
|---|---|---|---|
| `open` | `view`, `args?` | Opens a view by id on the desk (POST /api/desk/actions), focuses it, waits for it to draw | 20 s |
| `click` | one of `text`, `label`, `selector` | Moves the pointer to the target and clicks it with real mouse events | 13 s |
| `type` | one of `label`, `selector`; `text` | Clicks the field, selects what it holds, types the text a character at a time | 13 s + typing |
| `key` | `key` | Presses a key: one printable character or Enter, Escape, Tab, Backspace, Delete, Space, ArrowUp/Down/Left/Right, Home, End, PageUp, PageDown, with modifiers first (`Control+k`, `Shift+Tab`) | 5 s |
| `wait` | `ms` (1 to 10000) | Pauses | ms + 2 s |
| `wait_text` | `text`, `timeout_ms?` (≤ 15000, default 10000) | Waits until the text shows on the page | timeout + 2 s |
| `caption` | `text` (≤ 200), `ms` (500 to 10000) | A caption bar at the bottom for ms. It does not hold the steps: the next steps play under it; a new caption replaces it | — |
| `point` | one of `text`, `label` | Draws a ring around the target for 1.2 s (the step takes 1.2 s) | 13 s |
| `scroll` | `to` (`top` or `bottom`), or `text` | Scrolls the biggest scrolling area to its top or bottom, or the text into the middle | 13 s |
| `api` | `method` (GET, POST, PUT), `path` (/api/...), `body?` (JSON) | Calls the disposable instance, to seed data. Refused: /api/m/media/run, any non-GET under /api/m/media/, any change to /api/settings, /api/m/stage, /api/m/terminal, /api/m/browser, sign-in and accounts (/api/login, /api/logout, /api/identity/... and the other identity routes) | 15 s |

## Finding a target

- **text**: the visible text of an element, exact match first, then the same ignoring case, then an element that
  contains it; the smallest such element, preferring one inside a button, link, tab or field. Text a view shows in
  capitals (section labels) still matches as written in lower case.
- **label**: an `aria-label`, `placeholder`, `title` or `alt` that equals it, or a `<label>`'s text (its field).
- **selector**: a CSS selector, the first visible match. A last resort: class names change.
- A target is looked for until it shows (up to 10 s), scrolled into view, and must not be covered by something else
  (a dialog, a menu); the error says what covers it.

## Timing

The video's clock starts at the first frame. The report (steps.json) gives each step's `t_ms` (start) and `end_ms`,
`ok` or `error`, and the step. Rough lengths for planning: open about 0.7 s, click about 0.9 s (the pointer travels),
typing about 45 ms a character, point 1.2 s. The run holds the last frame (and any caption still up) for 1 s at the
end. The validate route and `stage_save` give an estimate (`estimate_ms`).

## Example

```json
[
  {"op": "caption", "text": "Create: make an image, a sound, a voice line or music", "ms": 3500},
  {"op": "open", "view": "create"},
  {"op": "wait", "ms": 2000},
  {"op": "caption", "text": "Describe what you want in a sentence", "ms": 3500},
  {"op": "type", "label": "What to make: subject, style, framing", "text": "A neon fox in a rainy alley, pixel art"},
  {"op": "wait_text", "text": "Estimated"},
  {"op": "point", "text": "Estimated"},
  {"op": "wait", "ms": 2000}
]
```
