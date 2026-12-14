import { parseDistrict, publicDistrict, type District, type PublicDistrict } from "./districtModel.ts"
import type { Pack } from "./plan"

export type PlacePage = { title: string; description: string; privateHook: string }
type Link = {
  id: string
  blockId: "diner"
  districtRevision: number
  districtDigest: string
  roomRevision: number
  roomId: string
  placeDigest: string
}
export type LinkedDraft = {
  version: 1
  kind: "linked-diner-draft"
  link: Link
  place: PlacePage
  district: District
  room: Pack
}
export type PlayerPack = {
  version: 1
  kind: "diner-player-view"
  audience: "player"
  link: { blockId: "diner"; roomId: "room" }
  place: Pick<PlacePage, "title" | "description">
  district: PublicDistrict
  room: Pack["objects"][0]["payload"]
}

const encoder = new TextEncoder()
const maxBytes = 256 * 1024

// JSON.parse handles syntax. Scan the original valid JSON before using any
// values, since a decoder otherwise silently chooses the last duplicate key.
export function readDraft(raw: unknown, label = "linked draft"): unknown {
  const text = typeof raw === "string" ? raw : JSON.stringify(raw)
  if (!text || encoder.encode(text).length > maxBytes) throw Error(`Choose a ${label} up to 256 KiB.`)
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch {
    throw Error(`Invalid JSON. Choose a ${label}.`)
  }
  const stack: Set<string>[] = []
  for (const token of text.matchAll(/"(?:\\.|[^"\\])*"\s*:?|[{}[\]]/g)) {
    const value = token[0]
    if (value === "{" || value === "[") {
      if (stack.length >= 20) throw Error("File is nested too deeply.")
      stack.push(new Set())
    } else if (value === "}" || value === "]") stack.pop()
    else if (value.endsWith(":")) {
      const key = (JSON.parse(value.slice(0, -1)) as string).toLowerCase()
      const fields = stack[stack.length - 1]
      if (fields.has(key)) throw Error("Duplicate field in the file.")
      fields.add(key)
    }
  }
  return parsed
}

export function record(raw: unknown, fields: string[], message: string): Record<string, unknown> {
  if (
    !raw ||
    typeof raw !== "object" ||
    Array.isArray(raw) ||
    Object.keys(raw).length !== fields.length ||
    fields.some((k) => !Object.hasOwn(raw, k))
  )
    throw Error(message)
  return raw as Record<string, unknown>
}

export function page(raw: unknown): PlacePage {
  const { title, description, privateHook } = record(
    raw,
    ["title", "description", "privateHook"],
    "Incomplete Place page.",
  )
  if (typeof title !== "string" || !title.trim() || title.length > 80 || /[\r\n\t]/.test(title))
    throw Error("Use a single-line place title of 1–80 characters.")
  if (
    typeof description !== "string" ||
    typeof privateHook !== "string" ||
    description.length > 2000 ||
    privateHook.length > 2000
  )
    throw Error("Use up to 2,000 characters each for public text and the private hook.")
  for (const field of [title, description, privateHook]) {
    if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f\ud800-\udfff]/u.test(field))
      throw Error("Place text contains an invalid character.")
  }
  return { title, description, privateHook }
}

export function canonical(value: unknown): string {
  return JSON.stringify(value, (_, part) =>
    part && typeof part === "object" && !Array.isArray(part)
      ? Object.fromEntries(
          Object.keys(part)
            .sort()
            .map((key) => [key, part[key]]),
        )
      : part,
  )
}

export async function digest(value: unknown) {
  if (!globalThis.crypto?.subtle) throw Error("Open Studio on localhost or HTTPS to verify linked drafts.")
  const bytes = await crypto.subtle.digest("SHA-256", encoder.encode(canonical(value)))
  return Array.from(new Uint8Array(bytes), (b) => b.toString(16).padStart(2, "0")).join("")
}

// The editor supplies its authenticated, validated room. Use parseLinked for
// untrusted files. Branches from one pair share a local ID, never a permission.
export async function linkDraft(district: District, room: Pack, place: PlacePage): Promise<LinkedDraft> {
  const d = parseDistrict(structuredClone(district))
  const copy = structuredClone(room)
  const p = page(place)
  const r = copy.proposal
  if (
    copy.version !== 1 ||
    copy.objects[0].id !== "room" ||
    !/^diner-[a-f0-9]{64}$/.test(r.id) ||
    !d.blocks.some((b) => b.id === "diner" && b.use === "diner")
  )
    throw Error("Choose a district with a diner and a validated room.")
  const [identity, districtDigest, placeDigest] = await Promise.all([
    digest([
      "linked-diner-v1",
      d.seed,
      d.variant,
      "diner",
      r.projectRef,
      r.provenance.generator,
      r.seed,
      r.variant,
      "room",
    ]),
    digest(d),
    digest(p),
  ])
  return {
    kind: "linked-diner-draft",
    version: 1,
    district: d,
    room: copy,
    place: p,
    link: {
      id: "link-" + identity,
      blockId: "diner",
      districtRevision: d.revision,
      districtDigest,
      roomRevision: r.revision,
      roomId: r.id,
      placeDigest,
    },
  }
}

export async function parseLinked(raw: unknown, validateRoom: (raw: unknown) => Promise<Pack>): Promise<LinkedDraft> {
  const draft = record(
    readDraft(raw),
    ["kind", "version", "district", "room", "place", "link"],
    "Choose a complete linked author draft. Player views cannot be edited.",
  )
  if (draft.kind !== "linked-diner-draft" || draft.version !== 1)
    throw Error("Expected a version 1 linked diner draft.")
  const district = parseDistrict(draft.district)
  const place = page(draft.place)
  const checked = await checkedRoom(draft.room, validateRoom)
  const linked = await linkDraft(district, checked, place)
  if (canonical(draft.link) !== canonical(linked.link))
    throw Error("Link mismatch. Re-export the district, room and Place page together from the editor.")
  return linked
}

// Construct a fresh allowlist at every level. Do not spread author objects
// into a player file, even when they currently look public.
export function projectPlayer(draft: LinkedDraft): PlayerPack {
  const { title, description } = page(draft.place)
  const d = parseDistrict(draft.district)
  const { w, h, door, items } = draft.room.objects[0].payload
  return {
    kind: "diner-player-view",
    version: 1,
    audience: "player",
    link: { blockId: "diner", roomId: "room" },
    place: { title, description },
    district: publicDistrict(d),
    room: {
      w,
      h,
      door: { x: door.x, y: door.y, w: door.w },
      items: items.map(({ id, type, x, y, w, h }) => ({ id, type, x, y, w, h })),
    },
  }
}

export async function checkedRoom(raw: unknown, validateRoom: (raw: unknown) => Promise<Pack>) {
  const room = record(raw, ["version", "proposal", "objects"], "The linked room is missing or invalid.")
  if (encoder.encode(JSON.stringify(room)).length > 128 * 1024) throw Error("The linked room exceeds 128 KiB.")
  const checked = await validateRoom(room)
  if (canonical(room) !== canonical(checked)) throw Error("The linked room changed during validation.")
  return checked
}
