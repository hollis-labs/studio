// Run with node --test modules/gamedesign/linked.test.mjs from Studio's root.
// The CLI shares the authenticated route's validator. Its input never leaves this process tree.
import assert from "node:assert/strict"
import { execFileSync } from "node:child_process"
import test from "node:test"
import { edit, generate, lockBlock } from "./web/districtModel.ts"
import { buildSelection, parseSelection, planSelection } from "./web/selection.ts"
import { linkDraft, parseLinked, projectPlayer } from "./web/linked.ts"

function check(args, input) {
  return JSON.parse(
    execFileSync("go", ["run", "./modules/gamedesign/cmd/packcheck", ...args], {
      input,
      encoding: "utf8",
      stdio: "pipe",
    }),
  )
}
const validate = async (room) => check(["/dev/stdin"], JSON.stringify(room))
const [room, alternative] = check(["--generate", "84"]).proposals
const district = generate(84, 0)
const place = { title: "Night stop", description: 'Try the "midnight" menu.', privateHook: "Silent bell 🗝️" }

test("public text, private notes and exact identity survive reopening", async () => {
  const draft = await linkDraft(district, room, place)
  const copy = await parseLinked(JSON.stringify(draft), validate)
  assert.equal(copy.place.privateHook, place.privateHook)
  const renamed = await linkDraft(district, room, { ...place, title: "The ferry café" })
  assert.equal(renamed.link.id, draft.link.id)
  assert.notEqual(renamed.link.placeDigest, draft.link.placeDigest)
  const relinked = await linkDraft(district, alternative, place)
  assert.notEqual(relinked.link.id, draft.link.id)
})

test("different forks of a district cannot substitute for each other at the same revision", async () => {
  const east = await linkDraft(lockBlock(district, "diner"), room, place)
  const west = await linkDraft(lockBlock(district, "ferry"), room, place)
  assert.equal(east.link.id, west.link.id)
  await assert.rejects(parseLinked({ ...east, district: west.district }, validate), /mismatch/)
  await assert.rejects(parseLinked({ ...east, room: alternative }, validate), /mismatch/)
  await assert.rejects(parseLinked({ ...east, place: { ...place, description: "Changed" } }, validate), /mismatch/)
})

test("reopen refuses ambiguous files, extra authority and invalid nested content", async () => {
  const draft = await linkDraft(district, room, place)
  const ambiguous = JSON.stringify(draft).replace('"title":', '"ti\\u0074le":"hidden","title":')
  await assert.rejects(parseLinked(ambiguous, validate), /Duplicate/)
  await assert.rejects(parseLinked({ ...draft, authorizeImport: true }, validate))
  await assert.rejects(parseLinked({ ...draft, place: { ...place, title: "  " } }, validate))
  await assert.rejects(parseLinked({ ...draft, district: { ...draft.district, streets: [] } }, validate))
  const broken = structuredClone(draft)
  broken.room.objects[0].payload.items[0].x = -10
  await assert.rejects(parseLinked(broken, validate))
  await assert.rejects(parseLinked(JSON.stringify(draft) + " ".repeat(256 * 1024), validate), /256 KiB/)
})

test("private moves and hooks have no effect on the player handout", async () => {
  for (const variant of [0, 1, 2]) {
    const d = generate(137, variant)
    const hidden = d.blocks.find((b) => b.id === "briefing")
    const moved = edit(d, hidden.id, { y: hidden.y - 5 })
    const before = await linkDraft(d, room, place)
    const after = await linkDraft(moved, room, { ...place, privateHook: "Keep it secret" })
    const handout = projectPlayer(after)
    assert.deepEqual(handout, projectPlayer(before))
    assert.equal(handout.place.description, place.description)
    assert.doesNotMatch(
      JSON.stringify(handout),
      /Keep it secret|privateHook|briefing|"locks"|proposal|manual|seed|Digest|changes/,
    )
    await assert.rejects(parseLinked(handout, validate))
    handout.room.items[0].x = -10
    assert.ok(after.room.objects[0].payload.items[0].x >= 0)
  }
})

const pick = { picked: ["page", "room"], linked: true, reuse: false, art: "Rose", message: "" }

test("a missing endpoint never silently changes the selection", async () => {
  const source = await linkDraft(district, room, place)
  assert.ok(planSelection(source, pick, source).missingMap)
  await assert.rejects(buildSelection(source, pick, source), /District needed/)
  const artwork = { ...pick, picked: ["art", "room"] }
  await assert.rejects(buildSelection(source, artwork), /original room/)
  const solo = await buildSelection(source, {
    ...pick,
    linked: false,
    picked: ["page"],
    message: "Review this\nwhen ready.",
  })
  const reopened = await parseSelection(JSON.stringify(solo), validate)
  assert.equal(reopened.message, "Review this\nwhen ready.")
  assert.equal(reopened.copies.page.description, place.description)
  assert.doesNotMatch(JSON.stringify(reopened), /privateHook|Silent bell|briefing|districtDigest|proposal/)
})

test("a reference binds to the exact district even across equal-ordinal forks", async () => {
  const source = await linkDraft(lockBlock(district, "diner"), room, place)
  const changed = await linkDraft(lockBlock(district, "ferry"), room, place)
  const target = structuredClone(source)
  const choice = { ...pick, reuse: true }
  const receipt = await buildSelection(source, choice, target)
  assert.equal(receipt.copies.map, undefined)
  assert.equal(receipt.links[0].via, "reuse")
  await parseSelection(receipt, validate, target)
  await assert.rejects(parseSelection(receipt, validate), /exact district/)
  await assert.rejects(parseSelection(receipt, validate, changed), /exact district/)
  await assert.rejects(buildSelection(source, choice, changed), /exact district/)
  target.district = changed.district
  await assert.rejects(parseSelection(receipt, validate, target), /exact district/)
})

test("a map copy is sanitized, independent and cannot bring in authority or hidden geometry", async () => {
  const hidden = district.blocks.find((b) => b.id === "briefing")
  const source = await linkDraft(edit(district, "briefing", { x: hidden.x + 5 }), room, place)
  const receipt = await buildSelection(source, { ...pick, picked: ["map", "page", "room"] })
  source.place.title = "Other text"
  source.room.objects[0].payload.items[0].x = -9
  const verified = await parseSelection(receipt, validate)
  assert.equal(verified.copies.page.title, place.title)
  assert.doesNotMatch(JSON.stringify(verified), /privateHook|Silent bell|briefing|manual/)
  await assert.rejects(parseSelection({ ...receipt, allowImport: true }, validate))
  await assert.rejects(parseSelection({ ...receipt, message: "Added later" }, validate))
  const broken = structuredClone(receipt)
  broken.links.pop()
  await assert.rejects(parseSelection(broken, validate), /Selection changed/)
  receipt.copies.map.blocks[0] = hidden
  await assert.rejects(parseSelection(receipt, validate))
})
