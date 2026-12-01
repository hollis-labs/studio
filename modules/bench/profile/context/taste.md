# Surface's taste and view rules (summary)

From Surface's `docs/taste.md` (direction set 30 November 2026) and `docs/building-a-view.md`, at the version Studio
pins. Much of taste.md is direction not yet built: the Surface Dark and Light themes, `OverlayPanel`, `Sidebar`,
`Widget`, `CardWell`, `WindowControls` and the roles `--well`, `--placeholder`, `--border-raised` do not exist yet.
Review against what the registry has; name a missing part as missing, do not ask a module to hand-make it.

## Building a view

- Compose installed registry components (`@/components/ui/*`). The registry owns appearance, interaction and variants;
  app code owns data and actions.
- Tailwind at a call site is for placement only: grid, flex, widths, gaps, alignment, margins. No font, colour,
  padding, radius or shadow overrides. A missing look is a new registry variant with specimens, not a restyle.
- Type roles, never literal sizes: `meta` 10/14 (ancillary, never essential), `label` 11/16 (labels, badges, table
  heads), `chrome` 12/16 (controls, navigation, row labels), `body` 13/20 (default), `title` 15/20, `heading` 20/28,
  `reading` 15/24 (long-form). `Text variant`, or `type-<role>` on native elements. Monospace is for identifiers,
  code, paths, key caps and tabular figures.
- The view kit: `Item size="dense"` rows, `Badge size="xs" tone` with `dot`, `Input controlSize="xs"`,
  `Toggle size="xs"`, `Progress density="compact"`, `BarButton`/labelled `IconButton`, `ViewHeader`, `ViewToolbar`,
  `SectionLabel`, `MetaLine`, `KeyValueStrip`, `WindowScope` around window bodies, shared cards with
  `density="inline"`.
- Check at 1280 and 390, a narrow tile, light and dark, all-mono, keyboard focus, accessible names, text scaling.

## Taste

1. Work first: organise around the task and the next action, not the data model.
2. Action in front, detail behind.
3. One frame per level. Between a window and a control at most one bordered container; a card never holds a card; a
   pane is not a card; a list is rows on a pane.
4. Calm: neutral surfaces, no accent hue. Colour means state only (success, warning, attention, destructive, info), in
   small amounts: a dot, a chip, an edge. The primary action is the inverse of the surface.
5. Chrome earns its place: a title shown once; rare controls in a menu.
6. Built the same way everywhere: one form for a header, a row, a chip, a card.
7. Every referenceable object has the standard action menu.
8. The agent is a co-driver: never takes focus from someone typing.
9. Keyboard and narrow are first class; nothing by hover alone.
10. Show the thing, not a form about it; edit in place.

Details worth checking in a review:

- Corners: windows, cards, panels 8; controls 6; chips 5. Focus on a text field is one thin line on its border.
- Hover, focus, selected, disabled and busy designed for every control; an enabled primary button differs from a
  disabled one without relying on hue.
- Cards: header (lead, title, muted meta, menu), body (up to three facts, at most one visual or well), footer (facts
  or actions); one primary action; state as a small chip or a tone edge, not a filled card.
- Rows: lead, title, muted meta line, one trailing slot; at most one chip; facts in the meta line separated by " · ".
  Numbers right-aligned and tabular; text left-aligned, never centred.
- Loading shows the shape of what is coming; an empty state says what the view is for and offers one action.
- Motion is short and has a reason; no bounce.
