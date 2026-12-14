// Synthetic parcels use metres from the north-west corner (+x east, +y south).
// All access lanes and boundaries derive from the same streets as the renderer.
export const variantNames = ["Beacon Quay", "Slipway Market", "Breakwater"] as const
export type Variant = 0 | 1 | 2
export type Point = [number, number]
export const uses = ["park", "market", "housing", "works", "civic"] as const
export type Use = (typeof uses)[number] | "ferry" | "diner" | "briefing" | "pier"
export const useNames: Record<Use, string> = {
  park: "Garden",
  market: "Market",
  housing: "Flats",
  works: "Shipworks",
  civic: "Library",
  ferry: "Public ferry",
  diner: "Night diner",
  briefing: "Briefing room",
  pier: "Pier",
}
export type Block = { id: string; x: number; y: number; w: number; h: number; use: Use }
const changes = ["generate", "move", "lock", "unlock", "waterfront", "repurpose"] as const
type Action = (typeof changes)[number]
export type District = {
  version: 1
  kind: "waterfront-district"
  seed: number
  variant: Variant
  revision: number
  shore: Point[]
  streets: { id: string; points: Point[] }[]
  blocks: Block[]
  locks: string[]
  manual: string[]
  changes: Action[]
}
export function lotName(b: Block) {
  if (b.id === "quay") return "Quay · " + useNames[b.use]
  return b.id.startsWith("plot-") ? useNames[b.use] + " " + (Number(b.id.slice(5)) + 1) : useNames[b.use]
}
const hand: Point[] = [
  [0, 265],
  [75, 265],
  [120, 275],
  [225, 275],
  [310, 265],
  [620, 265],
]
const bridge: Point[] = [
  [620, 265],
  [900, 265],
]
function shoreline(v: Variant, revised: boolean, jitter: number): Point[] {
  const xs = [
    [740, 740, 710, 710, 750, 750, 695, 695, 745, 745],
    [685, 695, 800, 800, 720, 720, 735, 795, 795, 700],
    [800, 775, 745, 695, 690, 720, 780, 785, 705, 685],
  ][v]
  return [0, 65, 115, 200, 245, 305, 380, 435, 485, 560].map((y, i) => [
    revised && i >= 7 ? [710, 710, 760][i - 7] + (v === 0 ? 60 : v === 1 ? -30 : 0) : xs[i] + jitter,
    y,
  ])
}
function streetsAndParcels(seed: number, v: Variant) {
  const dx = ((seed % 7) - 3) * 5,
    dy = ((Math.floor(seed / 7) % 5) - 2) * 5
  const x = [15, [180, 125, 220][v] + dx, [350, 290, 395][v], 535, 665]
  const y = [15, [130, 165, 105][v] + dy, 265, [405, 365, 430][v] + dy, 545]
  const streets: District["streets"] = [
    { id: "hand-street", points: hand },
    { id: "bridge", points: bridge },
    {
      id: "north",
      points: [
        [0, 15],
        [665, 15],
      ],
    },
    {
      id: "upper",
      points: [
        [0, y[1]],
        [665, y[1]],
      ],
    },
    {
      id: "lower",
      points: [
        [0, y[3]],
        [665, y[3]],
      ],
    },
    {
      id: "south",
      points: [
        [0, 545],
        [665, 545],
      ],
    },
  ]
  for (let i = 0; i < x.length; i++) {
    const start = v === 1 && i === 2 ? 1 : v === 2 && i === 1 ? 2 : 0
    const end = v === 1 && i === 1 ? 2 : v === 2 && i === 2 ? 3 : 4
    const stop = i === 1 ? 275 : 265
    const from: Point = [x[i], start === 2 ? stop : y[start]],
      to: Point = [x[i], end === 2 ? stop : y[end]]
    streets.push({ id: "avenue-" + i, points: [from, to] })
  }
  // A grid, alternating spines and a dock loop. Every block faces a through street.
  if (v === 2)
    streets.push({
      id: "pier-link",
      points: [
        [665, 15],
        [700, 15],
        [700, 85],
        [665, 105],
      ],
    })
  const parcels = Array.from({ length: 16 }, (_, i) => {
    const c = i % 4,
      r = Math.floor(i / 4),
      top = y[r] + (r === 2 ? 10 : 0)
    return { x: x[c] + 10, y: top + 10, w: x[c + 1] - x[c] - 20, h: y[r + 1] - top - 20 }
  })
  return { streets, parcels }
}
// V1 has seven avenue positions and five cross-street positions. Sample a
// different part of each cycle without changing how a saved seed replays.
export function freshDistrictSeed(previous: number) {
  const [random] = crypto.getRandomValues(new Uint32Array(1))
  const avenue = ((previous % 7) + 3 + (random & 1)) % 7
  const cross = ((Math.floor(previous / 7) % 5) + 2 + ((random >>> 1) & 1)) % 5
  // Only use complete cycles so the result always fits the v1 uint32 field.
  const cycle = Math.floor((random / 2 ** 32) * Math.floor(2 ** 32 / 35))
  return cycle * 35 + cross * 7 + avenue
}

export function generate(seed: number, variant: Variant): District {
  if (!Number.isSafeInteger(seed) || seed < 0 || seed > 4294967295 || ![0, 1, 2].includes(variant))
    throw Error("Unknown seed or district variant.")
  const { streets, parcels } = streetsAndParcels(seed, variant)
  const kinds: Use[][] = [
    [
      "housing",
      "civic",
      "park",
      "market",
      "housing",
      "briefing",
      "housing",
      "works",
      "market",
      "park",
      "diner",
      "ferry",
      "civic",
      "housing",
      "works",
      "park",
    ],
    [
      "works",
      "market",
      "market",
      "housing",
      "housing",
      "park",
      "diner",
      "market",
      "briefing",
      "civic",
      "market",
      "ferry",
      "park",
      "market",
      "housing",
      "park",
    ],
    [
      "park",
      "housing",
      "briefing",
      "civic",
      "works",
      "works",
      "park",
      "housing",
      "park",
      "diner",
      "works",
      "ferry",
      "housing",
      "park",
      "civic",
      "park",
    ],
  ]
  const blocks: Block[] = parcels.map((p, i) => {
    const use = kinds[variant][i]
    const id = i === 15 ? "quay" : ["diner", "ferry", "briefing"].includes(use) ? use : "plot-" + i
    const mx = Math.min(15, Math.floor((p.w - 40) / 10) * 5),
      my = Math.min(15, Math.floor((p.h - 35) / 10) * 5)
    return { id, use, x: p.x + mx + (((seed + i) % 3) - 1) * 5, y: p.y + my, w: p.w - mx * 2, h: p.h - my * 2 }
  })
  return {
    version: 1,
    kind: "waterfront-district",
    seed,
    variant,
    revision: 1,
    blocks,
    streets,
    shore: shoreline(variant, false, (seed % 15) - 7),
    locks: ["bridge", "hand-street"],
    manual: [],
    changes: ["generate"],
  }
}
function update(d: District, action: Action, delta: Partial<District>): District {
  if (d.revision >= 128) throw Error("This study has reached 128 edits. Export before generating a new set.")
  return { ...d, ...delta, revision: d.revision + 1, changes: [...d.changes, action] }
}
export function lockBlock(d: District, id: string) {
  if (!d.blocks.some((b) => b.id === id)) throw Error("Only a district block can be unlocked.")
  const locked = d.locks.includes(id)
  return update(d, locked ? "unlock" : "lock", {
    locks: locked ? d.locks.filter((key) => key !== id) : [...d.locks, id],
  })
}
function checkPosition(block: Block, p: { x: number; y: number; w: number; h: number }) {
  if (
    !Number.isInteger(block.x) ||
    !Number.isInteger(block.y) ||
    block.x % 5 !== 0 ||
    block.y % 5 !== 0 ||
    block.x < p.x ||
    block.y < p.y ||
    block.x + block.w > p.x + p.w ||
    block.y + block.h > p.y + p.h
  )
    throw Error("Stay inside the highlighted parcel to keep streets and entrances clear.")
}
export function edit(d: District, id: string, delta: Partial<Pick<Block, "x" | "y" | "use">>) {
  if (!d.blocks.some((b) => b.id === id)) throw Error("Unknown block.")
  if (d.locks.includes(id)) throw Error("Unlock the block before editing it.")
  const { parcels } = streetsAndParcels(d.seed, d.variant)
  const blocks = d.blocks.map((b, i) => {
    if (id !== b.id) return b
    if (delta.use && !b.id.startsWith("plot-")) throw Error("Choose a regular parcel to change its use.")
    const next = { ...b, ...delta }
    checkPosition(next, parcels[i])
    return next
  })
  return update(d, delta.use ? "repurpose" : "move", { blocks, manual: [...new Set([...d.manual, id])] })
}
export const parcelOf = (d: District, id: string) =>
  streetsAndParcels(d.seed, d.variant).parcels[d.blocks.findIndex((b) => b.id === id)]
export const keepQuay = (d: District) => d.locks.includes("quay") || d.manual.includes("quay")
export function reviseCoast(d: District) {
  const toPier = d.blocks.find((b) => b.id === "quay")?.use !== "pier"
  const replaced = d.changes.filter((c) => c === "waterfront").length % 2 === 0
  return update(d, "waterfront", {
    shore: shoreline(d.variant, replaced, (d.seed % 15) - 7),
    blocks: d.blocks.map((b) => (b.id !== "quay" || keepQuay(d) ? b : { ...b, use: toPier ? "pier" : "park" })),
  })
}
// Strict reconstruction for public geometry only. Neither arbitrary text nor
// extra fields (including on nested geometry) can survive a round trip.
function same(a: unknown, b: unknown): boolean {
  if (a === b) return true
  if (!a || !b || typeof a !== "object" || typeof b !== "object" || Array.isArray(a) !== Array.isArray(b)) return false
  const keys = Object.keys(a)
  return (
    keys.length === Object.keys(b).length &&
    keys.every((k) => Object.hasOwn(b, k) && same(Reflect.get(a, k), Reflect.get(b, k)))
  )
}
export function parseDistrict(raw: unknown): District {
  const d = raw as District
  if (!d || d.version !== 1 || d.kind !== "waterfront-district")
    throw Error("Expected a version 1 waterfront district.")
  const base = generate(d.seed, d.variant)
  if (
    !Array.isArray(d.blocks) ||
    d.blocks.length !== 16 ||
    !Array.isArray(d.changes) ||
    d.revision !== d.changes.length ||
    d.revision > 128 ||
    d.changes[0] !== "generate" ||
    !d.changes.every((c, i) => changes.includes(c) && (!i || c !== "generate"))
  )
    throw Error("Incomplete proposal or revision history.")
  const ids = base.blocks.map((b) => b.id)
  for (const list of [d.manual, d.locks]) {
    if (!Array.isArray(list) || list.length > 18 || new Set(list).size !== list.length)
      throw Error("Invalid protection list.")
  }
  if (!same(d.locks.slice(0, 2), base.locks) || ![...d.locks.slice(2), ...d.manual].every((id) => ids.includes(id)))
    throw Error("Unresolved block or protected street.")
  let lockCount = 0
  for (const step of d.changes) {
    if (step === "lock") lockCount++
    else if (step === "unlock") lockCount--
    if (lockCount < 0 || lockCount > base.blocks.length) throw Error("Invalid lock history.")
  }
  if (
    lockCount !== d.locks.length - base.locks.length ||
    d.manual.length > d.changes.filter((c) => c === "move" || c === "repurpose").length
  )
    throw Error("Missing lock or manual edit history.")
  const { parcels } = streetsAndParcels(d.seed, d.variant)
  const blocks = base.blocks.map((origin, i) => {
    const b = d.blocks[i]
    if (!b || b.id !== origin.id) throw Error("A location or parcel is missing.")
    const next = { ...origin }
    if (d.manual.includes(b.id)) {
      next.x = b.x
      next.y = b.y
      if (b.id.startsWith("plot-") && uses.some((u) => u === b.use)) next.use = b.use
      if ((b.x !== origin.x || b.y !== origin.y) && !d.changes.includes("move")) throw Error("Missing move history.")
      if (next.use !== origin.use && !d.changes.includes("repurpose")) throw Error("Missing land-use history.")
      checkPosition(next, parcels[i])
    }
    if (b.id === "quay" && b.use === "pier" && d.changes.includes("waterfront")) next.use = b.use
    return next
  })
  const verified: District = {
    ...base,
    blocks,
    revision: d.revision,
    manual: d.manual,
    locks: d.locks,
    changes: d.changes,
    shore: shoreline(d.variant, d.changes.filter((c) => c === "waterfront").length % 2 === 1, (d.seed % 15) - 7),
  }
  if (!same(verified, d))
    throw Error("Unexpected data, unsupported use or altered geometry. Check the original district.")
  return verified
}

export type PublicDistrict = Pick<District, "shore" | "streets" | "blocks">
export function publicDistrict(d: District): PublicDistrict {
  const base = generate(d.seed, d.variant)
  const point = ([x, y]: Point): Point => [x, y]
  const blocks = d.blocks.map(({ id, use, x, y, w, h }, i): Block => {
    if (use === "briefing") {
      // Leave no gap or telltale ID and never copy manually placed private geometry.
      const neutral = base.blocks[i]
      return { id: "plot-" + i, use: "housing", x: neutral.x, y: neutral.y, w: neutral.w, h: neutral.h }
    }
    return { id, use, x, y, w, h }
  })
  return {
    shore: d.shore.map(point),
    streets: d.streets.map(({ id, points }) => ({ id, points: points.map(point) })),
    blocks,
  }
}

// V1 street geometry repeats every 35 seeds, the coast every 15, and
// offsets every 3. Checking one 105-seed period requires no private history.
export function parsePublicDistrict(raw: unknown): PublicDistrict {
  const d = raw as PublicDistrict
  if (!d || !Array.isArray(d.blocks) || d.blocks.length !== 16)
    throw Error("Expected the complete public waterfront map.")
  for (const variant of [0, 1, 2] as const) {
    for (let seed = 0; seed < 105; seed++) {
      const { streets, parcels } = streetsAndParcels(seed, variant)
      if (!same(streets, d.streets)) continue
      const jitter = (seed % 15) - 7
      const shore = [false, true]
        .map((revised) => shoreline(variant, revised, jitter))
        .find((points) => same(points, d.shore))
      if (!shore) continue
      const base = generate(seed, variant)
      const verified = publicDistrict(base)
      verified.shore = shore
      for (const [i, b] of verified.blocks.entries()) {
        const incoming = d.blocks[i]
        if (!incoming || base.blocks[i].use === "briefing") continue
        b.x = incoming.x
        b.y = incoming.y
        checkPosition(b, parcels[i])
        if (b.id.startsWith("plot-") && uses.some((use) => use === incoming.use)) b.use = incoming.use
        if (b.id === "quay" && incoming.use === "pier") b.use = "pier"
      }
      if (same(verified, d)) return verified
    }
  }
  throw Error("Unexpected data or altered geometry in the public district.")
}
