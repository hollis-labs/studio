// The Component Workbench (bench/main): one of Surface's gallery specimens framed live, drawn by
// the app's own specimen page (/specimen.html, mountSpecimen) in the palette, mode, type style
// and viewport picked here, or two frames side by side to compare. The catalogue at the side
// (a picker in a narrow window), the looks above the stage, marks over the frames as in the
// Viewer (drag a box or click a pin while Mark is on), and the feedback exported as a note.
//
// The catalogue is the module's (GET catalogue, generated from the same gallery package). The
// marks are the core's (ref bench:<specimen id>), through the SDK. Export and Copy as markdown
// are the module's routes, so the agent's bench_export writes the same note.
import {
  addMark,
  Icon,
  type Mark,
  type ModuleWeb,
  replyMark,
  resolveMark,
  useAnchor,
  useMarks,
  type ViewProps,
} from "@hollis-labs/surface-page/sdk"
import { type PointerEvent, type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { InputGroup, InputGroupAddon, InputGroupInput } from "@/components/ui/input-group"
import { Item, ItemActions, ItemContent, ItemGroup, ItemTitle } from "@/components/ui/item"
import { Markdown } from "@/components/ui/markdown"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { ScrollArea } from "@/components/ui/scroll-area"
import { SectionLabel } from "@/components/ui/section-label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Separator } from "@/components/ui/separator"
import { Spinner } from "@/components/ui/spinner"
import { Text } from "@/components/ui/text"
import { Textarea } from "@/components/ui/textarea"
import { Toggle } from "@/components/ui/toggle"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { ViewHeader } from "@/components/ui/view-header"

// ---- what the module serves ------------------------------------------------------------------

interface Specimen {
  id: string
  section: string
  item?: string
  variant?: string
  state?: string
  title: string
}
interface Palette {
  id: string
  name: string
  mode: "light" | "dark"
}
interface Catalogue {
  surface: string
  registry: { url: string; ref: string }
  sections: { id: string; title: string }[]
  palettes: Palette[]
  specimens: Specimen[]
}

type Mode = "" | "light" | "dark"
type TypeStyle = "mixed" | "mono"
const VIEWPORTS = [390, 768, 1280] as const

/** How one frame draws the specimen. theme "" follows the palette's own mode. */
interface Look {
  palette: string
  theme?: Mode
  type: TypeStyle
  viewport: number
  /** "fit" scales the frame down to the stage; absent: actual size (100%), scrolling sideways. */
  zoom?: "fit"
}

/** The window's args: what reopening restores. */
interface Args {
  specimen?: string
  a: Look
  compare?: boolean
  b?: Look
}

/** Where a mark points: the frame's look (theme as drawn) and a box as fractions of the frame. */
interface Anchor {
  specimen: string
  palette: string
  theme: "light" | "dark"
  type: TypeStyle
  viewport: number
  x: number
  y: number
  w: number
  h: number
}

type Frame = "a" | "b"

const ref = (id: string) => `bench:${id}`
const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

function normalLook(raw: unknown, cat: Catalogue | null, fallback?: Partial<Look>): Look {
  const l = (raw && typeof raw === "object" ? raw : {}) as Partial<Look>
  const palette = cat?.palettes.some((p) => p.id === l.palette) ? (l.palette as string) : (fallback?.palette ?? cat?.palettes[0]?.id ?? "")
  const theme: Mode = l.theme === "light" || l.theme === "dark" ? l.theme : ""
  const type: TypeStyle = l.type === "mono" ? "mono" : "mixed"
  const viewport = VIEWPORTS.includes(l.viewport as (typeof VIEWPORTS)[number]) ? (l.viewport as number) : (fallback?.viewport ?? 1280)
  return l.zoom === "fit" ? { palette, theme, type, viewport, zoom: "fit" } : { palette, theme, type, viewport }
}

function argsOf(raw: Record<string, unknown> | undefined, cat: Catalogue | null): Args {
  const r = raw ?? {}
  const specimen = typeof r.specimen === "string" ? r.specimen : undefined
  const a = normalLook(r.a, cat)
  const b = r.b ? normalLook(r.b, cat) : undefined
  return { specimen, a, compare: r.compare === true && Boolean(b), b }
}

function modeOf(l: Look, cat: Catalogue): "light" | "dark" {
  if (l.theme) return l.theme
  return cat.palettes.find((p) => p.id === l.palette)?.mode ?? "dark"
}

function paletteName(id: string, cat: Catalogue) {
  return cat.palettes.find((p) => p.id === id)?.name ?? id
}

function describeLook(l: Look, cat: Catalogue) {
  const mode = modeOf(l, cat)
  return `${l.viewport} px, ${paletteName(l.palette, cat)}, ${mode}${l.theme ? "" : " (the palette's own)"}, ${l.type} type`
}

function sameLook(a: Anchor, l: Look, cat: Catalogue) {
  return a.palette === l.palette && a.theme === modeOf(l, cat) && a.type === l.type && a.viewport === l.viewport
}

function specimenURL(id: string, l: Look) {
  const q = new URLSearchParams({ specimen: id, palette: l.palette, type: l.type })
  if (l.theme) q.set("theme", l.theme)
  return `/specimen.html?${q.toString()}`
}

/** An element's width, kept up to date; the element may come and go (a callback ref). */
function useWidth(): [(el: HTMLElement | null) => void, number] {
  const [el, setEl] = useState<HTMLElement | null>(null)
  const [w, setW] = useState(0)
  useEffect(() => {
    if (!el) return
    const ro = new ResizeObserver((entries) => setW(entries[0]?.contentRect.width ?? 0))
    ro.observe(el)
    setW(el.getBoundingClientRect().width)
    return () => ro.disconnect()
  }, [el])
  return [setEl, w]
}

// ---- the catalogue -------------------------------------------------------------------------

function matches(s: Specimen, words: string[]) {
  const hay = [s.title, s.id, s.item, s.variant, s.state].filter(Boolean).join(" ").toLowerCase()
  return words.every((w) => hay.includes(w))
}

/** The catalogue: a search box and the specimens by section. */
function Rail({ cat, current, onPick }: { cat: Catalogue; current?: string; onPick: (id: string) => void }) {
  const [query, setQuery] = useState("")
  const words = query.toLowerCase().split(/\s+/).filter(Boolean)
  const found = cat.specimens.filter((s) => matches(s, words))
  const groups = cat.sections
    .map((sec) => ({ sec, items: found.filter((s) => s.section === sec.id) }))
    .filter((g) => g.items.length > 0)
  const currentRow = useRef<HTMLElement | null>(null)
  useEffect(() => {
    currentRow.current?.scrollIntoView({ block: "nearest" })
  }, [])
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="p-2">
        <InputGroup controlSize="xs">
          <InputGroupAddon>
            <Icon name="search" />
          </InputGroupAddon>
          <InputGroupInput
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search title, id, item, variant, state"
            aria-label="Search the specimens"
          />
        </InputGroup>
      </div>
      <ScrollArea className="min-h-0 flex-1">
        <div className="flex flex-col gap-3 px-2 pb-3">
          {groups.length === 0 && (
            <Text variant="meta" tone="muted" className="px-1">
              No specimen matches “{query}”.
            </Text>
          )}
          {groups.map(({ sec, items }) => (
            <section key={sec.id} className="flex flex-col gap-1" aria-label={sec.title}>
              <SectionLabel trailing={items.length}>{sec.title}</SectionLabel>
              <ItemGroup density="dense">
                {items.map((s) => (
                  <Item
                    key={s.id}
                    as="button"
                    size="dense"
                    selected={s.id === current}
                    ref={s.id === current ? (el: HTMLElement | null) => void (currentRow.current = el) : undefined}
                    onClick={() => onPick(s.id)}
                    title={s.id}
                  >
                    <ItemContent className="min-w-0">
                      <ItemTitle className="w-full min-w-0">
                        <span className="min-w-0 truncate">{s.title}</span>
                      </ItemTitle>
                    </ItemContent>
                  </Item>
                ))}
              </ItemGroup>
            </section>
          ))}
        </div>
      </ScrollArea>
      <Text variant="meta" tone="muted" className="px-3 py-1.5">
        {found.length} of {cat.specimens.length} · Surface {cat.registry.ref}
      </Text>
    </div>
  )
}

// ---- the look of one frame ------------------------------------------------------------------

function LookRow({
  label,
  look,
  cat,
  onChange,
}: {
  label?: ReactNode
  look: Look
  cat: Catalogue
  onChange: (l: Look) => void
}) {
  const items = cat.palettes.map((p) => ({ value: p.id, label: `${p.name} (${p.mode})` }))
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-x-3 gap-y-1.5" role="group" aria-label={`Look of frame ${label ?? "A"}`}>
      {label}
      <Select value={look.palette} onValueChange={(v) => v && onChange({ ...look, palette: String(v ?? "") })} items={items}>
        <SelectTrigger size="sm" aria-label="Palette" className="max-w-52 min-w-32">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {items.map((p) => (
            <SelectItem key={p.value} value={p.value}>
              {p.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      <ToggleGroup
        size="sm"
        spacing={0}
        variant="outline"
        value={[look.theme || "palette"]}
        onValueChange={(v: string[]) => v[0] && onChange({ ...look, theme: v[0] === "palette" ? "" : (v[0] as Mode) })}
        aria-label="Mode"
      >
        <ToggleGroupItem value="palette" aria-label="The palette's own mode" title="The palette's own mode">
          <Icon name="palette" />
        </ToggleGroupItem>
        <ToggleGroupItem value="light" aria-label="Light" title="Light">
          <Icon name="sun" />
        </ToggleGroupItem>
        <ToggleGroupItem value="dark" aria-label="Dark" title="Dark">
          <Icon name="moon" />
        </ToggleGroupItem>
      </ToggleGroup>
      <ToggleGroup
        size="sm"
        spacing={0}
        variant="outline"
        value={[look.type]}
        onValueChange={(v: string[]) => v[0] && onChange({ ...look, type: v[0] as TypeStyle })}
        aria-label="Type style"
      >
        <ToggleGroupItem value="mixed" aria-label="Mixed type">
          Mixed
        </ToggleGroupItem>
        <ToggleGroupItem value="mono" aria-label="Mono type">
          Mono
        </ToggleGroupItem>
      </ToggleGroup>
      <ToggleGroup
        size="sm"
        spacing={0}
        variant="outline"
        value={[String(look.viewport)]}
        onValueChange={(v: string[]) => v[0] && onChange({ ...look, viewport: Number(v[0]) })}
        aria-label="Viewport width"
      >
        {VIEWPORTS.map((v) => (
          <ToggleGroupItem key={v} value={String(v)} aria-label={`${v} pixels wide`}>
            <Icon name={v === 390 ? "smartphone" : v === 768 ? "tablet" : "monitor"} />
            {v}
          </ToggleGroupItem>
        ))}
      </ToggleGroup>
      <ToggleGroup
        size="sm"
        spacing={0}
        variant="outline"
        value={[look.zoom ?? "actual"]}
        onValueChange={(v: string[]) => {
          if (!v[0]) return
          const { zoom: _old, ...rest } = look
          onChange(v[0] === "fit" ? { ...rest, zoom: "fit" } : rest)
        }}
        aria-label="Zoom"
      >
        <ToggleGroupItem value="actual" aria-label="Actual size, 100%" title="Actual size: scroll sideways when wider than the stage">
          100%
        </ToggleGroupItem>
        <ToggleGroupItem value="fit" aria-label="Fit the stage" title="Scale down to fit the stage">
          Fit
        </ToggleGroupItem>
      </ToggleGroup>
    </div>
  )
}

// ---- one frame and its marks ----------------------------------------------------------------

function SpecimenFrame({
  specimen,
  look,
  cat,
  room,
  label,
  marks,
  numbers,
  active,
  marking,
  picked,
  onPick,
}: {
  specimen: Specimen
  look: Look
  cat: Catalogue
  /** The width the frame may take on the stage. */
  room: number
  label?: string
  marks: Mark[]
  numbers: Map<string, number>
  active: string
  marking: boolean
  picked: Anchor | null
  onPick: (a: Anchor) => void
}) {
  const frame = useRef<HTMLIFrameElement>(null)
  const sheet = useRef<HTMLDivElement>(null)
  const [height, setHeight] = useState<number | null>(null)
  const [drag, setDrag] = useState<{ x0: number; y0: number; x1: number; y1: number } | null>(null)
  const url = specimenURL(specimen.id, look)

  // The page in the frame says the specimen's height whenever it changes.
  useEffect(() => {
    const on = (e: MessageEvent) => {
      const d = e.data as { source?: string; height?: number } | null
      if (e.source !== frame.current?.contentWindow || d?.source !== "surface-gallery" || typeof d.height !== "number") return
      setHeight(Math.max(40, Math.ceil(d.height)))
    }
    window.addEventListener("message", on)
    return () => window.removeEventListener("message", on)
  }, [])
  useEffect(() => setHeight(null), [specimen.id])

  const fitScale = room > 0 ? Math.min(1, room / look.viewport) : 1
  const scale = look.zoom === "fit" ? fitScale : 1
  const h = height ?? 240
  const mode = modeOf(look, cat)

  const frac = (e: PointerEvent) => {
    const r = sheet.current?.getBoundingClientRect()
    if (!r) return { x: 0, y: 0 }
    return {
      x: Math.min(1, Math.max(0, (e.clientX - r.left) / r.width)),
      y: Math.min(1, Math.max(0, (e.clientY - r.top) / r.height)),
    }
  }
  const down = (e: PointerEvent) => {
    if (!marking) return
    const p = frac(e)
    setDrag({ x0: p.x, y0: p.y, x1: p.x, y1: p.y })
    ;(e.target as HTMLElement).setPointerCapture?.(e.pointerId)
  }
  const move = (e: PointerEvent) => {
    if (!drag) return
    const p = frac(e)
    setDrag({ ...drag, x1: p.x, y1: p.y })
  }
  const up = () => {
    if (!drag) return
    const box = { x: Math.min(drag.x0, drag.x1), y: Math.min(drag.y0, drag.y1), w: Math.abs(drag.x1 - drag.x0), h: Math.abs(drag.y1 - drag.y0) }
    const pin = box.w < 0.01 && box.h < 0.01
    const at = pin ? { x: drag.x0, y: drag.y0, w: 0, h: 0 } : box
    const r4 = (n: number) => Math.round(n * 10000) / 10000
    onPick({
      specimen: specimen.id,
      palette: look.palette,
      theme: mode,
      type: look.type,
      viewport: look.viewport,
      x: r4(at.x),
      y: r4(at.y),
      w: r4(at.w),
      h: r4(at.h),
    })
    setDrag(null)
  }

  const shown = marks.filter((m) => {
    const a = m.anchor as Anchor | undefined
    return a && sameLook(a, look, cat)
  })
  const pickedHere = picked && sameLook(picked, look, cat) ? picked : null

  return (
    <figure className="flex min-w-0 flex-col gap-1">
      <figcaption>
        <Text variant="meta" tone="muted" className="tabular-nums">
          {label ? `${label} · ` : ""}
          {look.viewport} at {Math.round(scale * 100)}% · {paletteName(look.palette, cat)} · {mode}
          {look.theme ? "" : " (palette's own)"} · {look.type}
          {shown.length > 0 ? ` · ${shown.length} ${shown.length === 1 ? "mark" : "marks"}` : ""}
        </Text>
      </figcaption>
      <div className="max-w-full overflow-x-auto">
      <div className="relative overflow-hidden border" style={{ width: look.viewport * scale + 2, height: h * scale + 2 }}>
        <iframe
          ref={frame}
          src={url}
          title={`${specimen.title}, ${describeLook(look, cat)}`}
          className="block origin-top-left border-0"
          style={{ width: look.viewport, height: h, transform: `scale(${scale})` }}
        />
        {height === null && (
          <div className="absolute inset-0 flex items-center justify-center">
            <Spinner />
          </div>
        )}
        {/* The marks made in this look, and the sheet a drag is made on (Viewer's way). */}
        <div
          ref={sheet}
          className={`absolute inset-0 ${marking ? "cursor-crosshair" : "pointer-events-none"}`}
          onPointerDown={down}
          onPointerMove={move}
          onPointerUp={up}
          aria-hidden={!marking}
        >
          {shown.map((m) => {
            const a = m.anchor as Anchor
            const pin = a.w === 0 && a.h === 0
            const on = m.id === active
            return (
              <div
                key={m.id}
                title={m.body}
                className={`absolute ${pin ? "size-0" : `rounded-sm border-2 ${on ? "border-primary bg-primary/10" : m.author === "agent" ? "border-info/80" : "border-warning/80"}`}`}
                style={{ left: `${a.x * 100}%`, top: `${a.y * 100}%`, width: `${a.w * 100}%`, height: `${a.h * 100}%` }}
              >
                <Badge size="xs" tone={on ? "info" : m.author === "agent" ? "info" : "warning"} className="-translate-x-1/2 -translate-y-1/2">
                  {numbers.get(m.id)}
                </Badge>
              </div>
            )
          })}
          {drag && (
            <div
              className="absolute rounded-sm border-2 border-dashed border-primary bg-primary/10"
              style={{
                left: `${Math.min(drag.x0, drag.x1) * 100}%`,
                top: `${Math.min(drag.y0, drag.y1) * 100}%`,
                width: `${Math.abs(drag.x1 - drag.x0) * 100}%`,
                height: `${Math.abs(drag.y1 - drag.y0) * 100}%`,
              }}
            />
          )}
          {pickedHere && (
            <div
              className={`absolute border-2 border-primary ${pickedHere.w === 0 ? "size-3 -translate-x-1/2 -translate-y-1/2 rounded-full bg-primary" : "rounded-sm bg-primary/10"}`}
              style={{
                left: `${pickedHere.x * 100}%`,
                top: `${pickedHere.y * 100}%`,
                width: pickedHere.w ? `${pickedHere.w * 100}%` : undefined,
                height: pickedHere.h ? `${pickedHere.h * 100}%` : undefined,
              }}
            />
          )}
        </div>
      </div>
      </div>
    </figure>
  )
}

// ---- the marks list -------------------------------------------------------------------------

function MarkRow({
  m,
  n,
  cat,
  inFront,
  active,
  onShow,
}: {
  m: Mark
  n: number
  cat: Catalogue
  inFront: boolean
  active: boolean
  onShow: () => void
}) {
  const a = m.anchor as Anchor | undefined
  const [replying, setReplying] = useState(false)
  const [text, setText] = useState("")
  const [error, setError] = useState("")
  const send = () => {
    if (!text.trim()) return
    replyMark(m.id, text.trim()).then(
      () => {
        setText("")
        setReplying(false)
        setError("")
      },
      (e) => setError(message(e)),
    )
  }
  const where = a
    ? `${a.w === 0 && a.h === 0 ? "pin" : "box"} · ${a.viewport} px · ${paletteName(a.palette, cat)} · ${a.theme} · ${a.type}`
    : "the whole specimen"
  return (
    <Item size="sm" selected={active} id={`mark-${m.id}`}>
      <ItemContent className="min-w-0">
        <ItemTitle className="w-full min-w-0 flex-wrap">
          <Badge size="xs" tone={m.author === "agent" ? "info" : "warning"}>
            {n}
          </Badge>
          <span>{m.author === "agent" ? "Agent" : "You"}</span>
          <Text variant="meta" tone="muted" className="min-w-0 truncate">
            {where}
            {inFront ? "" : " · not in front"}
          </Text>
        </ItemTitle>
        <Markdown>{m.body}</Markdown>
        {(m.replies ?? []).map((r, i) => (
          <div key={`${r.created}-${i}`} className="flex flex-col">
            <Text variant="label" tone="muted">
              {r.author === "agent" ? "Agent" : "You"} replied
            </Text>
            <Markdown>{r.body}</Markdown>
          </div>
        ))}
        {replying && (
          <div className="flex w-full flex-col gap-1.5">
            <Textarea
              autoFocus
              rows={2}
              value={text}
              placeholder="Reply"
              aria-label={`Reply to mark ${n}`}
              onChange={(e) => setText(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) send()
                if (e.key === "Escape") setReplying(false)
              }}
            />
            <div className="flex justify-end gap-2">
              <Button size="xs" variant="ghost" onClick={() => setReplying(false)}>
                Cancel
              </Button>
              <Button size="xs" disabled={!text.trim()} onClick={send}>
                Reply
              </Button>
            </div>
          </div>
        )}
        {error && (
          <Text variant="meta" tone="muted" role="status">
            {error}
          </Text>
        )}
      </ItemContent>
      <ItemActions>
        <Button size="icon-xs" variant="ghost" aria-label={inFront ? `Show mark ${n}` : `Show mark ${n} in its look`} title={inFront ? "Show" : "Show in its look"} onClick={onShow}>
          <Icon name="locate" />
        </Button>
        <Button size="icon-xs" variant="ghost" aria-label={`Reply to mark ${n}`} title="Reply" onClick={() => setReplying(true)}>
          <Icon name="reply" />
        </Button>
        <Button
          size="icon-xs"
          variant="ghost"
          aria-label={`Resolve mark ${n}`}
          title="Resolve"
          onClick={() => void resolveMark(m.id).catch((e) => setError(message(e)))}
        >
          <Icon name="check" />
        </Button>
      </ItemActions>
    </Item>
  )
}

// ---- the view -------------------------------------------------------------------------------

function Bench({ win, desk, api }: ViewProps) {
  const [cat, setCat] = useState<Catalogue | null>(null)
  const [catError, setCatError] = useState("")
  const [args, setArgsState] = useState<Args>(() => argsOf(win.args, null))
  const sent = useRef("")
  const [marking, setMarking] = useState(false)
  const [picked, setPicked] = useState<Anchor | null>(null)
  const [text, setText] = useState("")
  const [active, setActive] = useState("")
  const [shownFrame, setShownFrame] = useState<Frame>("a")
  const [status, setStatus] = useState("")
  const [busy, setBusy] = useState<"" | "export" | "copy">("")
  const [picking, setPicking] = useState(false)

  const [root, width] = useWidth()
  // The stage's width: the pane less its padding (p-3). Measured outside the scroll area, whose
  // content grows to fit what is in it.
  const [stage, mainWidth] = useWidth()
  const stageWidth = Math.max(0, mainWidth - 24)
  const narrow = width > 0 && width < 640

  useEffect(() => {
    api.get<Catalogue>("catalogue").then(setCat, (e) => setCatError(message(e)))
  }, [api])

  // The window's args are the truth: what the agent (bench_open) or a reopen brings is taken up;
  // what is changed here is written back.
  const argKey = JSON.stringify(win.args ?? {})
  useEffect(() => {
    if (!cat) return
    if (argKey === sent.current) return
    setArgsState(argsOf(win.args, cat))
  }, [argKey, cat])
  const update = useCallback(
    (next: Args) => {
      setArgsState(next)
      const a: Record<string, unknown> = { specimen: next.specimen, a: next.a, compare: next.compare || undefined, b: next.b }
      const clean = JSON.parse(JSON.stringify(a)) as Record<string, unknown>
      sent.current = JSON.stringify(clean)
      void desk.setArgs(win.id, clean)
    },
    [desk, win.id],
  )

  const specimen = cat?.specimens.find((s) => s.id === args.specimen)
  const marks = useMarks(specimen ? ref(specimen.id) : undefined)
  const open = useMemo(() => marks.filter((m) => m.status !== "resolved"), [marks])
  const numbers = useMemo(() => new Map(open.map((m, i) => [m.id, i + 1])), [open])

  const compare = Boolean(args.compare && args.b)
  const frames: { id: Frame; look: Look }[] = cat
    ? compare && args.b
      ? narrow
        ? [{ id: shownFrame, look: shownFrame === "b" ? args.b : args.a }]
        : [
            { id: "a", look: args.a },
            { id: "b", look: args.b },
          ]
      : [{ id: "a", look: args.a }]
    : []
  const sideBySide = frames.length === 2 && stageWidth >= 700
  const room = frames.length === 2 && sideBySide ? (stageWidth - 16) / 2 - 2 : stageWidth - 2

  // What is in front, for the agent's context.
  useEffect(() => {
    if (!cat) return
    if (!specimen) {
      desk.report(win.id, { kind: "data", ref: "bench:" })
      return
    }
    const looks = compare && args.b ? `A: ${describeLook(args.a, cat)}; B: ${describeLook(args.b, cat)}` : describeLook(args.a, cat)
    desk.report(win.id, { kind: "data", ref: ref(specimen.id), selection: `${specimen.id} (${specimen.title}) in ${looks}` })
  }, [desk, win.id, cat, specimen, compare, JSON.stringify(args)])

  // The window's name follows the specimen in front.
  const title = specimen ? `Workbench: ${specimen.title}` : ""
  useEffect(() => {
    if (title && win.title !== title) void desk.setTitle(win.id, title)
  }, [desk, win.id, win.title, title])

  const pick = (id: string) => {
    setPicked(null)
    setActive("")
    update({ ...args, specimen: id })
  }
  const setLook = (f: Frame, l: Look) => update(f === "a" ? { ...args, a: l } : { ...args, b: l })
  const toggleCompare = (on: boolean) => {
    if (!cat) return
    const b = args.b ?? { ...args.a, viewport: 390, theme: modeOf(args.a, cat) === "dark" ? "light" : "dark" }
    update({ ...args, compare: on, b })
    if (!on) setShownFrame("a")
  }

  const save = () => {
    if (!picked || !text.trim() || !specimen) return
    addMark({ ref: ref(specimen.id), body: text.trim(), anchor: picked }).then(
      (m) => {
        setPicked(null)
        setText("")
        setActive(m.id)
        setStatus("")
      },
      (e) => setStatus(`The mark was not saved: ${message(e)}`),
    )
  }

  const show = (m: Mark) => {
    setActive(m.id)
    const a = m.anchor as Anchor | undefined
    if (!a || !cat) return
    const inA = sameLook(a, args.a, cat)
    const inB = compare && args.b && sameLook(a, args.b, cat)
    if (inA || inB) {
      if (narrow) setShownFrame(inA ? "a" : "b")
      return
    }
    // Not in front: frame A takes the mark's look.
    const own = cat.palettes.find((p) => p.id === a.palette)?.mode
    update({ ...args, a: { palette: a.palette, theme: own === a.theme ? "" : a.theme, type: a.type, viewport: a.viewport, zoom: args.a.zoom } })
    if (narrow) setShownFrame("a")
  }

  const body = () => (specimen ? { specimen: specimen.id, a: args.a, b: compare ? args.b : undefined } : null)
  const exportNote = () => {
    const b = body()
    if (!b) return
    setBusy("export")
    api.post<{ title: string; open: number }>("export", b).then(
      (r) => setStatus(`Exported ${r.open} open ${r.open === 1 ? "mark" : "marks"} to the note “${r.title}”.`),
      (e) => setStatus(`Not exported: ${message(e)}`),
    ).finally(() => setBusy(""))
  }
  const copy = () => {
    const b = body()
    if (!b) return
    setBusy("copy")
    api
      .post<{ markdown: string; open: number }>("markdown", b)
      .then(async (r) => {
        await navigator.clipboard.writeText(r.markdown)
        setStatus(`Copied the feedback (${r.open} open ${r.open === 1 ? "mark" : "marks"}) as Markdown.`)
      })
      .catch((e) => setStatus(`Not copied: ${message(e)}`))
      .finally(() => setBusy(""))
  }

  const catalogueAnchor = useAnchor(win, "catalogue", "The specimen catalogue")
  const stageAnchor = useAnchor(win, "stage", "The specimen frames")
  const marksAnchor = useAnchor(win, "marks", "The marks on this specimen")

  if (!cat) {
    return (
      <div className="flex h-full items-center justify-center p-6">
        {catError ? (
          <Empty>
            <EmptyHeader>
              <EmptyTitle>The catalogue could not be read</EmptyTitle>
              <EmptyDescription>{catError}</EmptyDescription>
            </EmptyHeader>
          </Empty>
        ) : (
          <Spinner />
        )}
      </div>
    )
  }

  const facts = specimen ? [specimen.id, specimen.item && `item ${specimen.item}`, specimen.variant, specimen.state].filter(Boolean).join(" · ") : undefined

  const picker = (
    <Popover open={picking} onOpenChange={setPicking}>
      <PopoverTrigger render={<Button size="sm" variant="outline" className="max-w-full min-w-0" />}>
        <Icon name="swatch-book" />
        <span className="min-w-0 truncate">{specimen ? specimen.title : "Choose a specimen"}</span>
        <Icon name="chevrons-up-down" />
      </PopoverTrigger>
      <PopoverContent align="start" className="h-[min(32rem,70vh)] w-[min(22rem,calc(100vw-1.5rem))]">
        <Rail
          cat={cat}
          current={specimen?.id}
          onPick={(id) => {
            setPicking(false)
            pick(id)
          }}
        />
      </PopoverContent>
    </Popover>
  )

  const notInFront = open.filter((m) => {
    const a = m.anchor as Anchor | undefined
    return !a || !frames.some((f) => sameLook(a, f.look, cat))
  }).length

  return (
    <div ref={root} className="flex h-full min-h-0 flex-col">
      <ViewHeader
        title={specimen ? specimen.title : "Component Workbench"}
        description={facts ?? (narrow ? undefined : "Preview a Surface component live in the theme, mark what you see, export the feedback.")}
        primaryAction={{
          id: "export",
          label: "Export feedback",
          icon: <Icon name="notebook-pen" />,
          onSelect: exportNote,
          disabled: !specimen,
          pending: busy === "export",
        }}
        actions={[{ id: "copy", label: "Copy as markdown", icon: <Icon name="copy" />, onSelect: copy, disabled: !specimen, pending: busy === "copy" }]}
      >
        {narrow && picker}
        <Toggle size="sm" variant="outline" pressed={marking} onPressedChange={(p) => setMarking(p)} disabled={!specimen} aria-label="Mark: drag a box or click a pin on a frame">
          <Icon name="crosshair" />
          {marking ? "Marking" : "Mark"}
        </Toggle>
        <Toggle size="sm" variant="outline" pressed={compare} onPressedChange={toggleCompare} disabled={!specimen} aria-label="Compare two looks">
          <Icon name={sideBySide || !compare ? "columns-2" : "rows-2"} />
          Compare
        </Toggle>
        {narrow && compare && (
          <ToggleGroup size="sm" spacing={0} variant="outline" value={[shownFrame]} onValueChange={(v: string[]) => v[0] && setShownFrame(v[0] as Frame)} aria-label="Frame shown">
            <ToggleGroupItem value="a" aria-label="Frame A">
              A
            </ToggleGroupItem>
            <ToggleGroupItem value="b" aria-label="Frame B">
              B
            </ToggleGroupItem>
          </ToggleGroup>
        )}
      </ViewHeader>
      {status && (
        <Text variant="meta" tone="muted" role="status" className="px-3 py-1">
          {status}
        </Text>
      )}
      <div className="flex min-h-0 flex-1">
        {!narrow && (
          <>
            <aside ref={catalogueAnchor} className="flex w-64 shrink-0 flex-col" aria-label="Specimens">
              <Rail cat={cat} current={specimen?.id} onPick={pick} />
            </aside>
            <Separator orientation="vertical" />
          </>
        )}
        <main ref={stage} className="flex min-h-0 min-w-0 flex-1 flex-col">
          {specimen && (
            <>
              <div className="flex flex-col gap-2 px-3 py-2">
                {(compare && !narrow ? (["a", "b"] as Frame[]) : [frames[0]?.id ?? "a"]).map((f) => {
                  const look = f === "b" && args.b ? args.b : args.a
                  return (
                    <LookRow
                      key={f}
                      label={
                        compare ? (
                          <Badge size="xs" tone="neutral">
                            {f.toUpperCase()}
                          </Badge>
                        ) : undefined
                      }
                      look={look}
                      cat={cat}
                      onChange={(l) => setLook(f, l)}
                    />
                  )
                })}
              </div>
              <Separator />
            </>
          )}
          <ScrollArea className="min-h-0 flex-1">
            <div className="flex min-w-0 flex-col gap-4 p-3">
              {!specimen ? (
                <Empty>
                  <EmptyHeader>
                    <EmptyTitle>{args.specimen ? `No specimen “${args.specimen}”` : "Choose a specimen"}</EmptyTitle>
                    <EmptyDescription>
                      Pick a component from the catalogue to preview it live in Studio's theme, in any palette, mode, type style and width.
                    </EmptyDescription>
                  </EmptyHeader>
                  {narrow && picker}
                </Empty>
              ) : (
                <>
                  <div ref={stageAnchor} className={sideBySide ? "flex items-start gap-4" : "flex flex-col gap-4"}>
                    {frames.map((f) => (
                      <SpecimenFrame
                        key={`${f.id}:${specimen.id}`}
                        specimen={specimen}
                        look={f.look}
                        cat={cat}
                        room={room}
                        label={compare ? f.id.toUpperCase() : undefined}
                        marks={open}
                        numbers={numbers}
                        active={active}
                        marking={marking}
                        picked={picked}
                        onPick={(a) => {
                          setPicked(a)
                          setActive("")
                        }}
                      />
                    ))}
                  </div>
                  {marking && !picked && (
                    <Text variant="meta" tone="muted">
                      Drag a box over a frame, or click for a pin, then say what about it.
                    </Text>
                  )}
                  <section ref={marksAnchor} className="flex flex-col gap-1" aria-label="Marks">
                    <SectionLabel trailing={notInFront > 0 ? `${notInFront} in other looks` : undefined}>
                      Marks · {open.length} open
                    </SectionLabel>
                    {open.length === 0 ? (
                      <Text variant="meta" tone="muted">
                        No marks on this specimen yet. Turn on Mark, then drag a box or click a pin on a frame.
                      </Text>
                    ) : (
                      <ItemGroup>
                        {open.map((m) => {
                          const a = m.anchor as Anchor | undefined
                          return (
                            <MarkRow
                              key={m.id}
                              m={m}
                              n={numbers.get(m.id) ?? 0}
                              cat={cat}
                              inFront={Boolean(a && frames.some((f) => sameLook(a, f.look, cat)))}
                              active={m.id === active}
                              onShow={() => show(m)}
                            />
                          )
                        })}
                      </ItemGroup>
                    )}
                  </section>
                </>
              )}
            </div>
          </ScrollArea>
          {picked && (
            <div className="flex shrink-0 flex-col gap-2 p-2">
              <Separator />
              <Text variant="meta" tone="muted">
                {picked.w === 0 ? "A pin" : "A box"} on the {picked.viewport} px frame · {paletteName(picked.palette, cat)} · {picked.theme} · {picked.type}
              </Text>
              <Textarea
                autoFocus
                rows={2}
                placeholder={picked.w === 0 ? "What about this spot?" : "What about this part?"}
                aria-label="The mark's comment"
                value={text}
                onChange={(e) => setText(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === "Enter" && (e.metaKey || e.ctrlKey)) save()
                  if (e.key === "Escape") setPicked(null)
                }}
              />
              <div className="flex items-center justify-end gap-2">
                <Button size="sm" variant="ghost" onClick={() => setPicked(null)}>
                  Cancel
                </Button>
                <Button size="sm" disabled={!text.trim()} onClick={save}>
                  Mark it
                </Button>
              </div>
            </div>
          )}
        </main>
      </div>
    </div>
  )
}

export default { views: { "bench/main": Bench } } satisfies ModuleWeb
