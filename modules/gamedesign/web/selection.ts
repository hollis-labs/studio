import { parseDistrict, parsePublicDistrict, publicDistrict, type PublicDistrict } from "./districtModel.ts"
import { canonical, checkedRoom, digest, page, readDraft, record, type LinkedDraft, type PlayerPack } from "./linked.ts"
import type { Pack } from "./plan"

const order = ["page", "map", "room", "art"] as const
export type Item = (typeof order)[number]
export type Artwork = "Sea glass" | "Rose"
// Only these local proofs are available. A file cannot supply a path or URL.
export const proofId = "diner-a5229ce60f16e263c63a990f2fdee2ddc6aa01a3a12c57103b51dc69348f7ed4"
export const artHashes: Record<Artwork, string> = {
  "Sea glass": "8f5f64c8de829b6c908cff184d0b0d05394fa482087942ff1933c9d64ca84102",
  Rose: "6a7ef58d6265aaaedb97cabd2844209c5aea92bd2a3ba2046f56bbfe447f2854",
}

export type Choice = { picked: Item[]; linked: boolean; reuse: boolean; art: Artwork; message: string }
type Edge = {
  from: "page" | "art"
  to: "map" | "room"
  via: "copy" | "reuse"
  revision: number
  id: string
}
type Copies = {
  page?: PlayerPack["place"]
  map?: PublicDistrict
  room?: Pack
  art?: { title: Artwork; sha256: string; roomId: string }
}
export type SelectionPack = {
  kind: "diner-selection"
  version: 1
  audience: "author"
  id: string
  copies: Copies
  links: Edge[]
  message?: string
  mapRevision?: number
}

const stale =
  "The exact district is unavailable. Choose its original linked draft, or review a new selection with a district copy."

export function planSelection(source: LinkedDraft, choice: Choice, target?: LinkedDraft) {
  const items = order.filter((item) => choice.picked.includes(item))
  const linked = items.includes("page") && choice.linked
  const canReuse =
    !!target &&
    target.link.districtDigest === source.link.districtDigest &&
    target.district.revision === source.district.revision
  const reuse = linked && !items.includes("map") && choice.reuse && canReuse
  const hasProof = source.room.proposal.id === proofId
  const missingMap = linked && !items.includes("map") && !reuse
  const missingRoom = (linked || items.includes("art")) && !items.includes("room")
  let blocked = ""
  if (items.length !== choice.picked.length) blocked = "Unknown or duplicate selection."
  else if (!items.length) blocked = "Choose at least one item."
  else if (items.includes("art") && (!hasProof || !Object.hasOwn(artHashes, choice.art)))
    blocked = "This artwork requires its original room. Remove the artwork or choose its matching interior."
  else if (missingMap && choice.reuse) blocked = stale
  else if (missingMap && missingRoom) blocked = "District and interior needed."
  else if (missingMap) blocked = "District needed."
  else if (missingRoom) blocked = "Interior needed."
  else if (choice.message.length > 2000) blocked = "Use up to 2,000 characters for the message."
  return { items, linked, reuse, canReuse, hasProof, missingMap, missingRoom, blocked }
}

async function exactMap(target?: LinkedDraft) {
  if (!target) throw Error(stale)
  const district = parseDistrict(structuredClone(target.district))
  const id = await digest(district)
  if (id !== target.link.districtDigest || district.revision !== target.link.districtRevision) throw Error(stale)
  return { id, revision: district.revision }
}

function artwork(title: Artwork) {
  if (!Object.hasOwn(artHashes, title)) throw Error("Unknown local artwork.")
  return { title, sha256: artHashes[title], roomId: proofId }
}

// Reconstruct the only valid edge list from typed copies. A linked page has
// both endpoints or neither. Artwork shares the exact same copied interior.
async function seal(
  copies: Copies,
  linked: boolean,
  mapRevision: unknown,
  message: unknown,
  target?: LinkedDraft,
): Promise<SelectionPack> {
  if (!Object.keys(copies).length) throw Error("Choose at least one copy.")
  const links: Edge[] = []
  let revision: number | undefined
  if (copies.map) {
    if (typeof mapRevision !== "number" || !Number.isInteger(mapRevision) || mapRevision < 1 || mapRevision > 128)
      throw Error("The public district needs its revision.")
    revision = mapRevision
  }
  if (linked) {
    if (!copies.page || !copies.room) throw Error("A linked page requires a page and its interior.")
    const map = copies.map
      ? { via: "copy" as const, id: await digest(copies.map), revision: revision! }
      : { via: "reuse" as const, ...(await exactMap(target)) }
    links.push({ from: "page", to: "map", ...map })
  }
  for (const from of ["page", "art"] as const) {
    if (from === "page" ? !linked : !copies.art) continue
    const room = copies.room?.proposal
    if (!room || (from === "art" && room.id !== proofId)) throw Error("Artwork requires the exact matching interior.")
    links.push({ from, to: "room", via: "copy", id: room.id, revision: room.revision })
  }
  if (
    message !== undefined &&
    (typeof message !== "string" ||
      message.length > 2000 ||
      /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f\ud800-\udfff]/u.test(message))
  )
    throw Error("Use a plain text message up to 2,000 characters.")
  const payload = {
    kind: "diner-selection" as const,
    version: 1 as const,
    audience: "author" as const,
    copies,
    links,
    ...(revision !== undefined ? { mapRevision: revision } : {}),
    ...(typeof message === "string" && message.trim() ? { message } : {}),
  }
  return { ...payload, id: "selection-" + (await digest(payload)) }
}

// Snapshot only the requested items from an already validated Place.
// The UI revalidates the serialized snapshot before download and on reopen.
export async function buildSelection(
  source: LinkedDraft,
  choice: Choice,
  target?: LinkedDraft,
): Promise<SelectionPack> {
  const plan = planSelection(source, choice, target)
  if (plan.blocked) throw Error(plan.blocked)
  const copies: Copies = {}
  if (plan.items.includes("page")) {
    const { title, description } = page(source.place)
    copies.page = { title, description }
  }
  if (plan.items.includes("map")) copies.map = publicDistrict(parseDistrict(source.district))
  if (plan.items.includes("room")) copies.room = structuredClone(source.room)
  if (plan.items.includes("art")) copies.art = artwork(choice.art)
  const snapshot = await seal(
    copies,
    plan.linked,
    source.district.revision,
    choice.message,
    plan.reuse ? target : undefined,
  )
  if (
    plan.reuse &&
    (snapshot.links[0].id !== source.link.districtDigest ||
      snapshot.links[0].id !== (await digest(parseDistrict(source.district))))
  )
    throw Error(stale)
  return snapshot
}

export async function parseSelection(
  raw: unknown,
  validateRoom: (raw: unknown) => Promise<Pack>,
  target?: LinkedDraft,
): Promise<SelectionPack> {
  const pack = readDraft(raw, "selection") as SelectionPack
  if (
    !pack ||
    pack.kind !== "diner-selection" ||
    pack.version !== 1 ||
    pack.audience !== "author" ||
    !pack.copies ||
    typeof pack.copies !== "object" ||
    Array.isArray(pack.copies) ||
    !Array.isArray(pack.links) ||
    pack.links.length > 3
  )
    throw Error("Choose an author selection v1 file.")
  const copies: Copies = {}
  const c = pack.copies
  if (c.page !== undefined) {
    const fields = record(c.page, ["title", "description"], "Choose a page with only public title and description.")
    const { title, description } = page({ ...fields, privateHook: "" })
    copies.page = { title, description }
  }
  if (c.map !== undefined) copies.map = parsePublicDistrict(c.map)
  if (c.room !== undefined) copies.room = await checkedRoom(c.room, validateRoom)
  if (c.art !== undefined) copies.art = artwork(c.art?.title)
  const linked = pack.links.some((edge) => edge?.from === "page")
  const result = await seal(copies, linked, pack.mapRevision, pack.message, target)
  if (linked && !copies.map && result.links[0].id !== pack.links[0]?.id) throw Error(stale)
  if (canonical(pack) !== canonical(result))
    throw Error("Selection changed or links are invalid. Review the original copies again.")
  return result
}
