import { useEvent, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { useLayoutEffect, useReducer, useRef, useState } from "react"
import type { Fixture, Pack, Piece } from "./plan"

const topic = "gamedesign.suggestion"
type Context = { window: string; ref: string; generation: string; id: string }
type Suggestion = Context & { reason: string; type?: string; x?: number; y?: number }
type Phase = "new" | "explore" | "refine"
type Scope = Context & { pack: Pack; piece?: Piece; phase: Phase; claimed: boolean }
type Change = Pick<Context, "window" | "generation"> & {
  action: "generate" | "blank" | "edit"
  seed?: number
  variant?: number
  edits?: unknown[]
}
export function freshSeed(previous?: number) {
  const n = crypto.getRandomValues(new Uint32Array(1))[0]
  return n === previous ? (n + 1) >>> 0 : n
}

type Params = ViewProps & {
  phase: Phase
  editingField: () => boolean
  navigate: (target: "district" | "room", id: string) => void
  slot: number
  accept: (packs: Pack[], index: number, edit: boolean, base?: Pack) => boolean
  draft?: Pack
  selection?: Piece
  catalog: Fixture[]
  suspended: boolean
  preview: (pack: Pack, reason: string) => void
  reject: (reason: string) => void
}
function coordinate(value: unknown, max: number) {
  return (
    typeof value === "number" &&
    Number.isFinite(value) &&
    value >= 0 &&
    value <= max &&
    Math.round(value * 1000) / 1000 === value
  )
}
function matches(value: unknown, scope: Scope, catalog: Fixture[]): value is Suggestion {
  if (!scope.piece || !value || typeof value !== "object" || Array.isArray(value)) return false
  const s = value as Partial<Suggestion>
  if (s.window !== scope.window || s.ref !== scope.ref || s.generation !== scope.generation || s.id !== scope.id)
    return false
  // No lock, apply, arbitrary pack or other edit can be supplied by an event.
  if (!Object.keys(s).every((k) => ["window", "ref", "generation", "id", "reason", "type", "x", "y"].includes(k)))
    return false
  if (
    typeof s.reason !== "string" ||
    !s.reason.trim() ||
    s.reason.length > 480 ||
    Array.from(s.reason).length > 240 ||
    /[\p{Cc}\p{Cs}\p{Zl}\p{Zp}\ufffd]/u.test(s.reason)
  )
    return false
  if (s.type !== undefined && !catalog.some((f) => f.type === s.type)) return false
  if ((s.x !== undefined || s.y !== undefined) && (!coordinate(s.x, 12) || !coordinate(s.y, 8))) return false
  return (
    (s.type !== undefined && s.type !== scope.piece.type) ||
    (s.x !== undefined && (s.x !== scope.piece.x || s.y !== scope.piece.y))
  )
}

// A committed selection owns one short-lived suggestion generation. Each transition
// invalidates both its events and any validation request still in flight,
// even when undo returns to an earlier content-addressed pack.
export function useSuggestion({
  win,
  desk,
  api,
  draft,
  selection,
  catalog,
  suspended,
  preview,
  reject,
  phase,
  slot,
  accept,
  navigate,
  editingField,
}: Params) {
  const live = useRef<Scope | undefined>(undefined)
  const [epoch, renew] = useReducer((n: number) => n + 1, 0)
  const [checking, setChecking] = useState(false)
  useLayoutEffect(() => {
    const visibility = () => {
      live.current = undefined
      renew()
    }
    document.addEventListener("visibilitychange", visibility)
    return () => document.removeEventListener("visibilitychange", visibility)
  }, [])
  useLayoutEffect(() => {
    setChecking(false)
    if (!draft) return
    const ref = "gamedesign:" + (phase === "new" ? "new" : draft.proposal.id)
    const id = selection?.id ?? "room"
    const generation = !suspended && win.focused && !document.hidden ? globalThis.crypto?.randomUUID?.() : undefined
    if (generation)
      live.current = { window: win.id, ref, generation, id, pack: draft, piece: selection, phase, claimed: false }
    const items =
      phase === "new"
        ? []
        : draft.objects[0].payload.items.map(({ id, type, x, y }) => ({
            id,
            type,
            x,
            y,
            locked: draft.proposal.protectedIds.includes(id),
          }))
    desk.report(win.id, {
      kind: "data",
      ref,
      selection: id,
      ...(generation
        ? {
            extra: {
              generation,
              phase,
              ...(phase === "new"
                ? {}
                : {
                    seed: draft.proposal.seed,
                    items,
                    ...items.find((p) => p.id === id),
                  }),
            },
          }
        : suspended
          ? { extra: { busy: "review" } }
          : {}),
    })
    return () => {
      live.current = undefined
    }
  }, [desk, win.id, win.focused, draft, selection, suspended, epoch, phase, slot])

  useEvent("gamedesign.navigate", (event) => {
    const scope = live.current
    const request = event.data as { window?: string; generation?: string; target?: string; id?: string } | undefined
    if (
      event.topic !== "gamedesign.navigate" ||
      editingField() ||
      !scope ||
      scope.claimed ||
      !request ||
      request.window !== scope.window ||
      request.generation !== scope.generation ||
      document.hidden ||
      !desk.windows().some((w) => w.id === scope.window && w.focused)
    )
      return
    const { target, id = "" } = request
    if (target === "room") {
      if (!id || scope.phase === "new" || !scope.pack.objects[0].payload.items.some((p) => p.id === id)) return
    } else if (target !== "district" || id) return
    scope.claimed = true
    navigate(target, id)
    renew()
  })

  useEvent("gamedesign.explore", (event) => {
    const scope = live.current
    const { request, change } = (event.data ?? {}) as { request?: string; change?: Change }
    if (
      event.topic !== "gamedesign.explore" ||
      !request ||
      !/^[a-f0-9]{32}$/.test(request) ||
      !scope ||
      scope.claimed ||
      !change ||
      scope.phase === "refine" ||
      change.window !== scope.window ||
      change.generation !== scope.generation
    )
      return
    const valid = () =>
      live.current === scope && !document.hidden && desk.windows().some((w) => w.id === scope.window && w.focused)
    if (!valid()) return
    scope.claimed = true
    setChecking(true)
    void (async () => {
      let status = "rejected"
      let ref: string | undefined
      let undoable = false
      try {
        const { action, edits, variant = 0, seed = freshSeed(scope.pack.proposal.seed) } = change
        let packs: Pack[]
        let base: Pack | undefined
        const edit = action === "edit" && scope.phase !== "new"
        if (action === "generate") {
          if (scope.phase === "new") base = await api.get<Pack>("blank?seed=" + seed)
          packs = (await api.get<{ proposals: Pack[] }>("proposals?seed=" + seed)).proposals
        } else {
          const pack = edit ? scope.pack : await api.get<Pack>("blank?seed=" + seed)
          if (!valid()) return
          if (action === "edit" && !edit) base = pack
          if (action === "edit" && edits?.length) packs = [await api.post<Pack>("explore", { pack, edits })]
          else if (action === "blank") packs = [pack]
          else return
        }
        if (!valid() || !packs[variant]) return
        undoable = accept(packs, variant, edit, base)
        ref = "gamedesign:" + packs[variant].proposal.id
        status = "updated"
      } catch (e) {
        if (valid()) reject(e instanceof Error ? e.message : "Check room clearances.")
      } finally {
        if (live.current === scope) renew()
        await api.post("outcome", { request, status, ref, undoable }).catch(() => {})
      }
    })()
  })

  useEvent(topic, (event) => {
    const scope = live.current
    if (
      event.topic !== topic ||
      !scope ||
      scope.claimed ||
      scope.pack.proposal.protectedIds.includes(scope.id) ||
      !matches(event.data, scope, catalog)
    )
      return
    const valid = () =>
      live.current === scope && !document.hidden && desk.windows().some((w) => w.id === scope.window && w.focused)
    if (!valid()) return
    const { id, type, x, y, reason } = event.data
    scope.claimed = true
    setChecking(true)
    // Build a narrow request from the window's own draft. The engine checks
    // locks, collisions, catalogue dimensions and the protected walking lane.
    api
      .post<Pack>("revise", { pack: scope.pack, id, type, x, y })
      .then((next) => {
        if (!valid()) return
        const p = next.proposal
        if (p.revision !== scope.pack.proposal.revision + 1 || p.selectedRegion !== id || p.protectedIds.includes(id))
          throw Error("The revised furnishing no longer matches this selection.")
        preview(next, reason.trim())
      })
      .catch((e) => {
        if (valid()) reject(e instanceof Error ? e.message : "The change failed placement checks.")
      })
      .finally(() => {
        if (live.current === scope) renew()
      })
  })
  return checking
}
