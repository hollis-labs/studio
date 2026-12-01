# The Component Workbench

The window (`bench`) frames one gallery specimen from Surface's catalogue, drawn by Studio's own specimen page
(`/specimen.html?specimen=<id>&palette=<id>&theme=light|dark&type=mixed|mono`) with Studio's installed registry
components and theme. Nothing in it is a screenshot: it is the component, live.

## What is in front

- **Specimen:** an id `<section>/<name>` (`controls/button-outline`), with its registry `item` (`button`), and the
  `variant` and `state` it shows when it shows one. Some specimens are compositions with no single item.
- **Look:** palette (one of the gallery palettes; each has its own mode), mode (light, dark, or the palette's own),
  type style (`mixed`: sans body with mono chrome where the theme says; `mono`: mono everywhere), viewport (390, 768
  or 1280 CSS px, the frame's width; the frame is scaled down to fit the window and its height follows the
  specimen).
- **Compare:** frame A and frame B side by side (stacked in a narrow window), each with its own look.

The context block carries the specimen and each frame's look, and how many marks are open.

## Tools

| Tool | Level | Use |
|---|---|---|
| `bench_specimens` | read | Search the catalogue (title, id, item, variant, state); lists sections and palettes too |
| `bench_source` | read | The registry item's source at Studio's pinned Surface version (`specimen` or `item`) |
| `bench_marks` | read | The marks on a specimen: comment, where, author, replies (open only unless `include_resolved`) |
| `bench_mark` | write | Pin a comment to a box or pin on the frame (the owner is asked) |
| `bench_open` | act | Move the bench to a specimen and look; `compare` adds frame B |
| `bench_export` | act | The open marks and their threads as a new note, opened |

## Marks

A mark is on ref `bench:<specimen id>`. Its anchor is
`{specimen, palette, theme, type, viewport, x, y, w, h}`: the look of the frame it was made on (theme is the mode it
drew in), and a box as fractions of that frame's width and height (`w = h = 0` is a pin). A frame shows the marks
made in its own look; the list beside it shows all of the specimen's open marks. Owner marks and yours look the
same apart from the author.

For a box: x and w are fractions of the viewport width (at 1280 px, 0.1 is 128 px); y and h are fractions of the
specimen's height, which depends on the specimen. Specimens have about 16 px of padding on every side.
