import { useEvent, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { useLayoutEffect, useReducer, useRef, useState } from "react"
import type { Fixture, Pack, Piece } from "./plan"

const topic = "gamedesign.suggestion"
type Context = { window: string; ref: string; generation: string; id: string }
type Suggestion = Context & { reason: string; type?: string; x?: number; y?: number }
type Scope = Context & { pack: Pack; piece: Piece; claimed: boolean }

type Params = ViewProps & {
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
  if (!value || typeof value !== "object" || Array.isArray(value)) return false
  const s = value as Partial<Suggestion>
  if (s.window !== scope.window || s.ref !== scope.ref || s.generation !== scope.generation || s.id !== scope.id) return false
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
export function useSuggestion({ win, desk, api, draft, selection, catalog, suspended, preview, reject }: Params) {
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
    if (!draft || !selection) return
    const ref = "gamedesign:" + draft.proposal.id
    const { id, type, x, y } = selection
    const locked = draft.proposal.protectedIds.includes(id)
    const generation = !suspended && win.focused && !document.hidden ? globalThis.crypto?.randomUUID?.() : undefined
    if (generation && !locked)
      live.current = { window: win.id, ref, generation, id, pack: draft, piece: selection, claimed: false }
    desk.report(win.id, {
      kind: "data",
      ref,
      selection: id,
      ...(generation ? { extra: { generation, type, x, y, locked } } : {}),
    })
    return () => {
      live.current = undefined
    }
  }, [desk, win.id, win.focused, draft, selection, suspended, epoch])

  useEvent(topic, (event) => {
    const scope = live.current
    if (event.topic !== topic || !scope || scope.claimed || !matches(event.data, scope, catalog)) return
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
