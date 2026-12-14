# Diner exchange v1

This study exchanges a self-contained, detached, player-visible draft. The fixture is synthetic. A copy grants no publication rights and contains no delivery address, credentials, art files, private text or encounter state.

## Try the sample

Run these commands from the Studio root. The first emits a fresh batch of candidates and the catalog. The second checks one exported pack and prints its canonical copy. The last must fail because the room depends on a missing set.

```sh
go run ./modules/gamedesign/cmd/packcheck --generate 84
go run ./modules/gamedesign/cmd/packcheck modules/gamedesign/testdata/last-ferry.json
go run ./modules/gamedesign/cmd/packcheck modules/gamedesign/testdata/missing-set.json
```

Take **one** member of the generated `proposals` array to validate or reopen. The generator accepts unsigned 32-bit seeds. Its three templates vary the seating and service layout. The current diner-v2 generator moves seating groups, counters and tables. Generate suggests a fresh seed. Enter the same seed to reproduce a layout within its generator version. Existing diner-v1 drafts keep their exact replay rules.

## Reading a pack

[pack.schema.json](pack.schema.json) describes the structural contract in JSON Schema 2020-12. [Last Ferry](testdata/last-ferry.json) is a complete example. Readers must also run the semantic validator before using any labels or previews. It rejects unknown versions, unexpected fields, duplicates, changed dependencies, invalid placements, stale revision IDs and unrecorded edits. Input is limited to 128 KiB and 128 edits. Use the original JSON bytes for validation to detect duplicate keys before a parser collapses them.

| Field | Meaning |
| --- | --- |
| `proposal` | Project and input revisions, generator and example Kit revision, constraints, seed, selected region, protected IDs, edit recipe and change log. Project and Kit references are synthetic. |
| `objects[0]` | The `room` object. Its payload holds the exact editable geometry including placement. Preview this geometry directly. |
| `objects[1]` | The linked `set` object. Its closed `furnishing-set` payload holds the item types and quantities. Catalog consumers can take the payload alone and apply their own placement checks. This loses the original arrangement. |
| `proposal.previewRefs` | Local references to render from the checked copy. No remote fetch. |
| `proposal.dependencies` | The `room` must travel with its `set` for this profile. Both Studio export and reopen use the complete pack. |

Room coordinates start in the upper left. X increases rightward and Y downward. Each prop is an axis-aligned rectangle in metres at 1:1 scale, snapped to millimetres. The 12 × 8 m shell and south door are fixed. A 1.5 m aisle centered at x = 6 runs from y = 3 to the entrance. Its final metre leaves the full 2 m doorway clear. Fixtures may touch edges. They cannot overlap, interrupt this walk or leave the shell. This check covers that route only. Full navigation, token movement and destination-specific placement still need the consuming editor.

## Explore before refining

Use **New → Room** to start with an empty floor, a template or the embedded agent. **District** starts from an existing waterfront layout. Open a validated room or district JSON file to continue editing. Clone keeps the original alongside the branch. Both operate on window-local copies. Export to keep work before closing or refreshing. Linked place drafts still open in Place.

Default to Explore for creative work. Let the author and agent change the same draft, keep each coherent gesture or agent turn undoable, and show the result on the canvas. Use Refine when the author wants precise proposals. Selecting a direction never grants permission to export, publish or spend. Keep questions in chat and reserve review prompts for consequential decisions.

In a room, click to add a fixture, drag it onto the floor to place it, or drop it onto another piece to swap. Select a piece to move, lock or remove it. **Clone** makes a branch for comparison. **Refine** turns agent edits into one selected-item preview with Apply and Dismiss. The author can still position objects directly. Return to Explore to keep sketching. The agent can discuss district choices but cannot yet change district geometry.

## Editing and reopening

The module exposes `GET /proposals?seed=84`, `POST /revise` and `POST /validate` under its authenticated module route. Validation takes a pack directly. Revision takes `pack` and a furnishing `id` plus one of these choices.

- Omit other fields to request the template's suggested replacement.
- Provide `type` to swap the catalog entry while retaining its center.
- Provide both `x` and `y` to place it by the upper left corner. An optional `type` swaps the item in the same edit.
- Provide `locked` alone to lock or unlock one furnishing. Other edits to a locked item fail.

A successful edit returns a fresh pack. Object IDs and furnishing IDs remain stable within the pack, even when types change. A rejected move leaves the original available. The detached tools are `game_design_propose` and `game_design_validate`. The live pair `game_design_canvas` and `game_design_explore` is scoped to one focused draft and generation. The view checks a change against its own copy and acknowledges the result. A lost response is an unknown outcome. Inspect before taking further action. Use `game_design_selection` and `game_design_suggest` for previews. See [delegation](delegation.md) for optional external critique.

`GET /blank?seed=84` returns a single editable room. `POST /explore` takes a complete pack and an edits array. A batch supports add, move, replace and remove. Add assigns an ID and can find free space when coordinates are omitted. Locked pieces and invalid final layouts reject the whole operation. A transaction occupies one revision. The current limits are 32 operations per transaction, 128 total and 64 fixtures on the floor.

## Identity and review

The integer revision is an ordinal. For an exact revision use the opaque `proposal.id`. The reference implementation computes it as `diner-` plus the lowercase SHA-256 hex digest of its compact Go JSON serialization with the ID field empty. Replay uses the recorded generator version, seed, variant and ordered edit log. The validator returns only the fully reproduced projection, including all saved geometry. Preserve the v1 replay implementation when introducing a new generator.

Two different branches at the same ordinal have different IDs. An identical retry has the same ID. A digest checks content identity, and confers no authority. Older intact copies remain reopenable. Studio has no import ledger or external project head in this study.

A future destination must recheck access, current source revisions, selected objects, destination and approval for the exact ID before cloning a copy. Record the ID with the destination to detect duplicate imports. After an ambiguous result, query that record before retrying. Reject stale approvals and require a new human decision after edits. Any selective transfer needs its own dependency and audience checks.


## Waterfront district study

The [district schema](district.schema.json) describes an independent author copy. A district contains its own shoreline, streets, footprint rectangles and local links. It includes the location of the briefing room. Keep it private. It does not include the interior pack, pinned rationale, marks, chat, assets or permissions. Use the room exchange separately to keep the diner furnishing layout.

Choose District, compare proposals, and move a parcel. Lock it and preview a waterfront revision. Use Review to download the open geometry. Reopening validates a copy before it enters the workspace. The map uses metres from the northwest corner of a 900 × 560 m extent, with east along +x and south along +y. Footprint positions describe the upper left. The bridge and hand-drawn street stay fixed across variants. The ferry, diner and briefing IDs identify local footprints, never destination records.

Use the structural schema to inspect a candidate and the versioned model in `web/districtModel.ts` for the actual checks. The parser reconstructs the procedural base and checks geometry and protection lists. The short change list describes kinds of edits. It cannot prove authorship or reconstruct every intermediate step. Keep exact exported geometry. Any future transfer needs a separate reviewed envelope with the current destination, authority, dependencies, content identity and audience.

## Linked Place drafts and player views

The **linked author draft** contains a full district, the complete diner pack and a Place page. Keep it private. Use it to continue editing across sessions. The **player view** contains display data only. Neither file performs an import, grants permissions, or changes a campaign. The original standalone district and room formats still open independently.

| Field | Contract |
| --- | --- |
| `kind`, `version` | `linked-diner-draft`, 1 for author copies. `diner-player-view`, 1 with `audience: "player"` for handouts. |
| `place` | Plain text. A title requires a visible character, a single line and up to 80 UTF-16 code units. Public description and author-only private hook each allow up to 2,000. |
| `link.id` | Local identity of the district/room pairing. Editing either endpoint or the page preserves this ID. Choosing another layout seed or variant creates a different pairing. |
| `link.blockId` | The district's `diner` footprint enters the linked `room` object. |
| `link.districtRevision`, `link.districtDigest` | District ordinal and exact full district hash. |
| `link.roomRevision`, `link.roomId` | Room ordinal and exact existing diner proposal ID. |
| `link.placeDigest` | Hash of the full page, including the private hook. Retain only on the author side. |

The two extra digests are lowercase SHA-256 hex of compact UTF-8 JSON. Serialize per ECMAScript JSON.stringify, sorting object keys recursively in UTF-16 order and preserving array order. The link ID uses the same algorithm over the following array and prepends `link-` to the result.

```text
["linked-diner-v1", district.seed, district.variant, "diner", proposal.projectRef,
 proposal.provenance.generator, proposal.seed, proposal.variant, "room"]
```

Branches and retries from the same source layouts deliberately share a local identity. Compare all three exact content references to distinguish edits at the same ordinal. These digests cannot prove authenticity or freshness. A valid older copy can still reopen. This study has no global project identity or import ledger.

### Reopen and share

Pass the original UTF-8 text to `parseLinked` in [linked.ts](web/linked.ts). It limits input to 256 KiB, rejects duplicate fields and deep nesting, reconstructs the district with `parseDistrict`, checks text, and passes only the nested diner pack to Studio's authenticated `POST /validate` route for replay. The returned room and all recomputed references must match. Validate before replacing the active draft. Use localhost or HTTPS for Web Crypto. Never treat a player view as an author draft.

Use `projectPlayer` only on a verified draft. It constructs public text, room fixtures and navigation geometry from an explicit field list. An ordinary housing block at the procedural parcel origin replaces the briefing footprint. No private marker, moved briefing coordinates, private hook, seed, edit history, author digest, pin, or lock state is copied. The public links are fixed local labels. Public street geometry can still identify a known synthetic template. Review public prose for anything accidentally disclosed before sharing. The projection cannot infer secrets written into public fields.

Register [district](district.schema.json), [room](pack.schema.json), [linked](linked.schema.json) and [player](player.schema.json) JSON Schema 2020-12 documents by their declared IDs. Schema checks cover structure. Semantic checks and permissions remain separate. Run the linked behavior tests from Studio's root with Node and Go on macOS or Linux.

```sh
node --test modules/gamedesign/linked.test.mjs
```

## Selective author review

Use the Place selection flow for an explicit subset of a linked draft. [Selection v1](selection.schema.json) is an author review file. A recipient can reopen the selection for inspection without replacing their local draft. Use the linked author format to continue editing everything or the player view for public distribution. No selection sends a message, writes to a project or grants any import or publishing rights.

| Item | What travels | Required links |
| --- | --- | --- |
| Place page | Plain title and public description only | Detach for a standalone page, or link to both a district and an interior. |
| District | Player-safe streets, coastline and public footprints with a source revision | Copy the public geometry or explicitly reuse the exact district in an available linked author draft. |
| Interior | Full validated diner pack, including its furnishing set and edit recipe | One copy serves both a linked page and any artwork. |
| Artwork | Local proof name, PNG SHA-256 and exact room proposal ID | Requires the matching interior copy. No path, URL, embedded image or remote retrieval. |

**Exact matches.** A copied district link carries the SHA-256 of the projected public geometry. Its ordinal records which revision the author selected. A reused district link carries the full district digest and ordinal from the checked author copy. It contains no district geometry. Keep the matching linked draft available. An unavailable target, changed position, different lock or conflicting branch stops reopening even if the revision number matches. To share a standalone selection, return to the source and explicitly include the public district instead. Only the district must match when resolving reuse. Changes to the target's unrelated page or interior do not replace the selected copies.

The approved Sea glass and Rose proofs are local `harbor-v1` assets bound to a single exact room ID. A different furnishing layout, including a fork at the same revision, cannot use them. The descriptor is a content address for compatible readers. This version checks against a fixed local proof catalog. A reader without those bytes must report unavailable artwork. It must never guess a substitute, fetch an arbitrary path, or initiate a generation job.

**Review boundary.** Selection files are author-only. The room recipe, optional note and reference digests can disclose author context. The private hook and briefing marker are excluded, and moves of the hidden footprint do not affect copied map geometry. A reuse digest can distinguish two private district versions. Review your own public prose and message before sharing. Messages preserve line breaks and use up to 2,000 UTF-16 code units. A blank message is omitted.

[selection.ts](web/selection.ts) computes blocked dependencies without adding items, snapshots the requested copies, and seals them with `selection-` plus the canonical SHA-256 of the envelope excluding its ID. Editing an item, link or note requires a new review. Pass only validated source and target snapshots to the planner. Before export and on reopen, `parseSelection` validates the complete file, independently reconstructs its dependency graph, rechecks any reuse target, validates room copies with Studio's authenticated endpoint and verifies the digest. Only a room copy goes to that endpoint. The public map checker uses the v1 procedural geometry cycle and parcel rules without retaining a generator seed in the selection.

Register the selection schema after the four exchange schemas above. Use the linked behavior test command for conflict and privacy cases. A valid selection fingerprints its content. It cannot establish provenance, actual ownership, a current project head, or the recipient's authority. Any future acceptance flow must recheck those with the destination before a write.

## Work with the embedded agent

In Game Design, select the west lamp in the room and choose **Open agent**. Ask “Show this lamp half a metre to the right.” The Game Design profile follows the focused room on the Nanite runner unless another profile is pinned. An edit reads the current selection and requests a preview. The inspector and canvas show the proposed placement. Choose **Apply** to accept it, **Dismiss** to leave the room unchanged, or **Undo** after applying. Export the draft to keep it across sessions.

The selection generation identifies one view of a furnishing. It is a freshness marker, never an authorization credential. Changing focus, leaving the tab, reopening the draft or starting another preview invalidates an outstanding suggestion. The server checks the target again and the canvas validates the proposed change against the exact draft, including protected items, footprint, doors and collisions. Delivery of an event alone does not mean the user has seen or accepted the change.

For feedback, ask for a spatial review or art direction. Both specialist variants report to the same conversation. Only the parent can request a preview. See [external design review](delegation.md) for the optional Codex route.
