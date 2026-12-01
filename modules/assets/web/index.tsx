// The Assets library (assets/library): every asset the design and audio suites have made, from
// the module's index. A filter bar, a grid of cards and a detail pane with the preview, the
// provenance, the lineage and the actions. At a narrow width the detail replaces the grid.
// It reads GET /search and GET /asset/{suite}/{id}, and refreshes on assets.changed (a sync
// changed the index) and media.changed (a paid call made something new).
//
// Variations go through the media module (POST /api/m/media/run), never to a suite: the
// media module's estimate, spend limits, approval card and ledger apply.
//
// The detail pane shows the projects an asset belongs to (made under them, or assigned) as
// cite chips, and assigns it to another: the projects module's routes (of_asset, assets),
// left out when the app has no projects module.
import { CiteRef, Icon, type ModuleWeb, useEvent, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Badge, type BadgeTone } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { IconButton } from "@/components/ui/icon-button"
import { Identifier } from "@/components/ui/identifier"
import { Input } from "@/components/ui/input"
import { Item, ItemContent, ItemDescription, ItemTitle } from "@/components/ui/item"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { MetaLine } from "@/components/ui/meta-line"
import { ScrollArea } from "@/components/ui/scroll-area"
import { SectionLabel } from "@/components/ui/section-label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Separator } from "@/components/ui/separator"
import { Spinner } from "@/components/ui/spinner"
import { Text } from "@/components/ui/text"
import { ViewHeader } from "@/components/ui/view-header"

interface Asset {
  suite: string
  id: string
  created_at: string
  kind: string
  format: string
  width?: number
  height?: number
  duration_s?: number
  provider: string
  model: string
  tool: string
  prompt: string
  parents: string[]
  cost_usd: number | null
  cost_note: string
  cost_is_estimate: boolean
  params: Record<string, unknown>
  job_id: string
  sha256: string
  bytes?: number
  mime: string
  license_note: string
  ai_generated?: boolean
  manifest_read: boolean
  missing: boolean
}

interface Link {
  suite: string
  id: string
  kind?: string
  prompt?: string
  tool?: string
  indexed: boolean
  missing?: boolean
}

interface Variation {
  tool: string
  input: Record<string, unknown>
  summary: string
}

interface Detail extends Asset {
  lineage: { parents: Link[]; children: Link[] }
  file_url: string
  file_available: boolean
  variation?: Variation
  variation_note?: string
}

interface SuiteStatus {
  suite: string
  state: "never" | "syncing" | "ok" | "down"
  error?: string
  last_ok?: string
  present: number
  missing: number
  unread: number
}

interface Facet {
  suite?: string
  value: string
  count: number
}

interface Page {
  total: number
  assets: Asset[]
  providers: Facet[]
  kinds: Facet[]
  suites: SuiteStatus[]
}

/** What media's POST /run returns (media.Result), as far as this page reads it. */
interface MediaResult {
  status: string
  message?: string
  asset_ids?: string[]
  cost: string
}

const ALL = "all"
const PAGE = 60
const NARROW = 640

const fileUrl = (a: { suite: string; id: string }) =>
  `/api/m/assets/file/${encodeURIComponent(a.suite)}/${encodeURIComponent(a.id)}`

function money(v: number): string {
  if (v > 0 && v < 0.01) return `$${v.toFixed(4)}`
  return `$${v.toFixed(2)}`
}

function when(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime())
    ? iso
    : d.toLocaleString(undefined, { year: "numeric", month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })
}

function bytes(n?: number): string {
  if (n === undefined) return ""
  if (n < 1024) return `${n} B`
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(1)} KB`
  return `${(n / 1024 / 1024).toFixed(1)} MB`
}

function seconds(s?: number): string {
  if (s === undefined || s === null) return ""
  if (s < 60) return `${s.toFixed(1)} s`
  return `${Math.floor(s / 60)}:${String(Math.round(s % 60)).padStart(2, "0")}`
}

function dims(a: Asset): string {
  if (a.width && a.height) return `${a.width}×${a.height}`
  if (a.duration_s !== undefined && a.duration_s !== null) return seconds(a.duration_s)
  return ""
}

const isImage = (a: Asset) => a.suite === "design" && (a.kind === "raster" || a.format === "svg")
const isAudio = (a: Asset) => a.suite === "audio" && (a.kind === "audio" || /^(mp3|wav|ogg|m4a|flac|opus)$/.test(a.format))
const isVideo = (a: Asset) => /^(mp4|webm|mov|m4v)$/.test(a.format)
const pixelated = (a: Asset) => (a.width ?? 999) <= 128 && (a.height ?? 999) <= 128

function kindIcon(a: Asset): string {
  if (a.kind === "3d") return "box"
  if (a.kind === "vector") return "pen-tool"
  if (isAudio(a)) return "audio-lines"
  if (isVideo(a)) return "film"
  if (a.kind === "raster") return "image"
  return "file"
}

const STATE: Record<SuiteStatus["state"], { tone: BadgeTone; label: string }> = {
  ok: { tone: "success", label: "synced" },
  syncing: { tone: "info", label: "syncing" },
  down: { tone: "destructive", label: "unreachable" },
  never: { tone: "warning", label: "not synced yet" },
}

/** POST to another module's route (media's). The sdk's api is scoped to this module's own. */
async function postJSON<T>(path: string, body: unknown): Promise<T> {
  const res = await fetch(path, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) })
  const text = await res.text()
  let data: unknown = null
  try {
    data = text ? JSON.parse(text) : null
  } catch {
    data = text
  }
  if (!res.ok) throw new Error((data as { error?: string } | null)?.error ?? `${res.status} ${res.statusText}`)
  return data as T
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** GET another module's route (the projects module's). */
async function getJSON<T>(path: string): Promise<T> {
  const res = await fetch(path)
  const data = (await res.json().catch(() => null)) as unknown
  if (!res.ok) throw new Error((data as { error?: string } | null)?.error ?? `${res.status} ${res.statusText}`)
  return data as T
}

/** A project an asset belongs to (the projects module's GET of_asset). */
interface AssetProject {
  slug: string
  name: string
  made: boolean
  assigned: boolean
}

/** The asset's projects as chips, and "Add to project…". Nothing when the app has no projects module. */
function AssetProjects({ d }: { d: Detail }) {
  const [mine, setMine] = useState<AssetProject[] | null>(null)
  const [all, setAll] = useState<{ slug: string; name: string }[]>([])
  const [note, setNote] = useState("")
  const [busy, setBusy] = useState(false)
  const load = useCallback(() => {
    getJSON<{ projects: AssetProject[] }>(`/api/m/projects/of_asset/${encodeURIComponent(d.suite)}/${encodeURIComponent(d.id)}`).then(
      (r) => setMine(r.projects),
      () => setMine(null),
    )
    getJSON<{ projects: { slug: string; name: string }[] }>("/api/m/projects/list?status=active").then(
      (r) => setAll(r.projects),
      () => setAll([]),
    )
  }, [d.suite, d.id])
  useEffect(() => {
    setNote("")
    load()
  }, [load])
  useEvent("projects.changed", load)
  if (mine === null) return null
  const add = async (slug: string) => {
    setBusy(true)
    setNote("")
    try {
      await postJSON(`/api/m/projects/project/${encodeURIComponent(slug)}/assets`, { suite: d.suite, asset_id: d.id })
      load()
    } catch (e) {
      setNote(message(e))
    }
    setBusy(false)
  }
  const free = all.filter((p) => !mine.some((m) => m.slug === p.slug))
  return (
    <section className="flex flex-col gap-1.5">
      <SectionLabel>Projects</SectionLabel>
      <div className="flex flex-wrap items-center gap-2">
        {mine.length === 0 && (
          <Text variant="meta" tone="muted">
            In no project.
          </Text>
        )}
        {mine.map((p) => (
          <span key={p.slug} className="inline-flex items-center gap-1">
            <CiteRef refId={{ kind: "studio.project", canonical: p.slug }} raw={`studio.project:${p.slug}`} label={p.name} />
            <Text variant="meta" tone="muted">
              {[p.made ? "made" : "", p.assigned ? "assigned" : ""].filter(Boolean).join(", ")}
            </Text>
          </span>
        ))}
      </div>
      {free.length > 0 && (
        <Select value="" onValueChange={(v) => v && void add(String(v))} items={free.map((p) => ({ value: p.slug, label: p.name }))} disabled={busy}>
          <SelectTrigger size="sm" aria-label="Add to project" className="max-w-56">
            <SelectValue placeholder="Add to project…" />
          </SelectTrigger>
          <SelectContent>
            {free.map((p) => (
              <SelectItem key={p.slug} value={p.slug}>
                {p.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
      {note && (
        <Text variant="meta" tone="muted" role="status">
          {note}
        </Text>
      )}
    </section>
  )
}

/** The width of an element, followed. */
function useWidth(ref: React.RefObject<HTMLElement | null>): number {
  const [w, setW] = useState(0)
  useEffect(() => {
    const el = ref.current
    if (!el) return
    const ro = new ResizeObserver((entries) => setW(entries[0]?.contentRect.width ?? 0))
    ro.observe(el)
    setW(el.getBoundingClientRect().width)
    return () => ro.disconnect()
  }, [ref])
  return w
}

function FilterSelect({
  label,
  value,
  onChange,
  items,
}: {
  label: string
  value: string
  onChange: (v: string) => void
  items: { value: string; label: string }[]
}) {
  return (
    <Select value={value} onValueChange={(v) => onChange(String(v ?? ALL))} items={items}>
      <SelectTrigger size="sm" aria-label={label} className="max-w-40 min-w-24">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        {items.map((o) => (
          <SelectItem key={o.value} value={o.value}>
            {o.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}

/** The picture on a card: the image itself, or what stands for a sound, a vector or a model. */
function Thumb({ a }: { a: Asset }) {
  const [broken, setBroken] = useState(false)
  if (isImage(a) && !broken) {
    return (
      <img
        src={fileUrl(a)}
        alt={a.prompt || a.id}
        loading="lazy"
        onError={() => setBroken(true)}
        className={`max-h-full max-w-full object-contain ${pixelated(a) ? "[image-rendering:pixelated] size-full" : ""}`}
      />
    )
  }
  return (
    <div className="flex flex-col items-center gap-1">
      <Icon name={kindIcon(a)} className="size-8" aria-hidden="true" />
      <Text variant="meta" tone="muted">
        {isAudio(a) ? seconds(a.duration_s) || a.format : a.format}
      </Text>
    </div>
  )
}

function CostBadge({ a }: { a: Asset }) {
  if (a.cost_usd === null || a.cost_usd === undefined) {
    return (
      <Badge size="xs" tone="neutral">
        {a.manifest_read ? "no cost recorded" : "not read yet"}
      </Badge>
    )
  }
  return (
    <span className="inline-flex items-center gap-1.5">
      <span>{money(a.cost_usd)}</span>
      <Badge size="xs" tone={a.cost_is_estimate ? "attention" : "neutral"}>
        {a.cost_is_estimate ? "estimate" : "reported"}
      </Badge>
    </span>
  )
}

function Card({ a, selected, onSelect }: { a: Asset; selected: boolean; onSelect: () => void }) {
  return (
    <Item
      as="button"
      variant="outline"
      size="xs"
      selected={selected}
      onClick={onSelect}
      className="min-w-0 flex-col flex-nowrap items-stretch overflow-hidden"
      title={a.prompt}
    >
      <div className="flex aspect-square w-full items-center justify-center overflow-hidden">
        <Thumb a={a} />
      </div>
      <ItemContent className="w-full min-w-0">
        <ItemTitle className="line-clamp-2 w-full min-w-0 wrap-break-word">{a.prompt || a.id}</ItemTitle>
        <ItemDescription className="w-full min-w-0 truncate">
          {[a.provider || a.suite, a.kind, a.cost_usd ? money(a.cost_usd) : ""].filter(Boolean).join(" · ")}
        </ItemDescription>
      </ItemContent>
    </Item>
  )
}

function Preview({ d }: { d: Detail }) {
  if (!d.file_available) {
    return (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>No preview</EmptyTitle>
          <EmptyDescription>
            {d.missing ? "The suite no longer lists this asset." : "Its file is not on this host, or not inside the suite's home."}
          </EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }
  if (isImage(d)) {
    return (
      <div className="flex max-h-80 w-full items-center justify-center overflow-hidden">
        <img
          src={d.file_url}
          alt={d.prompt || d.id}
          className={`max-h-80 max-w-full object-contain ${pixelated(d) ? "[image-rendering:pixelated] h-64 w-64" : ""}`}
        />
      </div>
    )
  }
  if (isAudio(d)) {
    // biome-ignore lint/a11y/useMediaCaption: generated sound effects and music have no captions
    return <audio controls preload="metadata" src={d.file_url} className="w-full" aria-label={`Play ${d.id}`} />
  }
  if (isVideo(d)) {
    // biome-ignore lint/a11y/useMediaCaption: generated clips have no captions
    return <video controls preload="metadata" src={d.file_url} className="max-h-80 w-full" aria-label={`Play ${d.id}`} />
  }
  return (
    <div className="flex h-32 items-center justify-center">
      <Icon name={kindIcon(d)} className="size-10" aria-hidden="true" />
    </div>
  )
}

function Lineage({ title, links, empty, onOpen }: { title: string; links: Link[]; empty: string; onOpen: (l: Link) => void }) {
  return (
    <section className="flex flex-col gap-1">
      <SectionLabel>{title}</SectionLabel>
      {links.length === 0 ? (
        <Text variant="meta" tone="muted">
          {empty}
        </Text>
      ) : (
        links.map((l) => (
          <Item key={`${l.suite}/${l.id}`} as="button" size="dense" disabled={!l.indexed} onClick={() => onOpen(l)} title={l.prompt}>
            <ItemContent className="min-w-0">
              <ItemTitle className="w-full min-w-0">
                <Identifier>{l.id}</Identifier>
                {l.missing && (
                  <Badge size="xs" tone="warning">
                    missing
                  </Badge>
                )}
                {!l.indexed && (
                  <Badge size="xs" tone="neutral">
                    {l.suite ? `${l.suite} suite, not indexed` : "not indexed"}
                  </Badge>
                )}
              </ItemTitle>
              {l.prompt && <ItemDescription className="truncate">{[l.tool, l.prompt].filter(Boolean).join(": ")}</ItemDescription>}
            </ItemContent>
          </Item>
        ))
      )}
    </section>
  )
}

type VarState = { pending?: boolean; result?: MediaResult; error?: string }

function DetailPane({
  d,
  narrow,
  onBack,
  onOpenLink,
  api,
  desk,
}: {
  d: Detail
  narrow: boolean
  onBack: () => void
  onOpenLink: (l: Link) => void
  api: ViewProps["api"]
  desk: ViewProps["desk"]
}) {
  const [opening, setOpening] = useState(false)
  const [note, setNote] = useState("")
  const [vary, setVary] = useState<VarState>({})
  useEffect(() => {
    setNote("")
    setVary({})
  }, [d.suite, d.id])

  const open = () => {
    setOpening(true)
    api.post(`open/${encodeURIComponent(d.suite)}/${encodeURIComponent(d.id)}`).then(
      () => {
        setOpening(false)
        setNote("Opened in the Viewer.")
      },
      (e) => {
        setOpening(false)
        setNote(message(e))
      },
    )
  }
  const copy = () => {
    navigator.clipboard?.writeText(d.id).then(
      () => setNote(`Copied ${d.id}.`),
      () => setNote(`Could not copy; the id is ${d.id}.`),
    )
  }
  const variations = async () => {
    const v = d.variation
    if (!v) return
    const ok = await desk.confirm({
      title: "Make a variation?",
      message: `${v.summary} Over a spend limit, the Media module asks you on an approval card first.`,
      confirmLabel: "Make it",
    })
    if (!ok) return
    setVary({ pending: true })
    try {
      const res = await postJSON<MediaResult>("/api/m/media/run", { tool: v.tool, input: v.input })
      setVary({ result: res })
      // The new image is the suite's; bring the index up to date so it shows.
      if (res.status === "done") api.post("sync").catch(() => {})
    } catch (e) {
      setVary({ error: message(e) })
    }
  }

  const params = Object.entries(d.params ?? {})
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex min-w-0 items-center gap-2 px-3 py-2">
        {narrow && <IconButton label="Back to the library" icon={<Icon name="arrow-left" />} onClick={onBack} />}
        <Icon name={kindIcon(d)} className="size-4 shrink-0" aria-hidden="true" />
        <Identifier className="min-w-0 truncate">{d.id}</Identifier>
        {d.missing && (
          <Badge size="xs" tone="warning">
            missing
          </Badge>
        )}
        {!narrow && <IconButton label="Close" icon={<Icon name="x" />} variant="close" onClick={onBack} className="ml-auto" />}
      </div>
      <Separator />
      <ScrollArea className="min-h-0 flex-1">
        <div className="flex flex-col gap-4 p-3">
          <Preview d={d} />
          <div className="flex flex-wrap gap-2">
            <Button size="sm" onClick={open} disabled={opening || !d.file_available} aria-busy={opening || undefined}>
              {opening ? <Spinner /> : <Icon name="scan-search" />}
              Open in Viewer
            </Button>
            <Button size="sm" variant="outline" onClick={copy}>
              <Icon name="copy" />
              Copy id
            </Button>
            {d.suite === "design" && d.kind === "raster" && (
              <Button
                size="sm"
                variant="outline"
                onClick={variations}
                disabled={!d.variation || vary.pending}
                aria-busy={vary.pending || undefined}
                title={d.variation ? d.variation.summary : d.variation_note}
              >
                {vary.pending ? <Spinner /> : <Icon name="sparkles" />}
                Variations
              </Button>
            )}
          </div>
          {note && (
            <Text variant="meta" tone="muted" role="status">
              {note}
            </Text>
          )}
          {d.suite === "design" && d.kind === "raster" && !d.variation && d.variation_note && (
            <Text variant="meta" tone="muted">
              {d.variation_note}
            </Text>
          )}
          {(vary.pending || vary.result || vary.error) && (
            <section className="flex flex-col gap-1" aria-live="polite">
              <SectionLabel>Variation</SectionLabel>
              {vary.pending && <Text tone="muted">Through Media's spend limits; waiting for the suite (or your approval)…</Text>}
              {vary.result && (
                <>
                  <span className="flex flex-wrap items-center gap-2">
                    <Badge size="xs" tone={vary.result.status === "done" ? "success" : vary.result.status === "denied" ? "warning" : "info"} dot>
                      {vary.result.status}
                    </Badge>
                    <Text>{vary.result.cost}</Text>
                  </span>
                  {vary.result.message && <Text tone="muted">{vary.result.message}</Text>}
                  {vary.result.asset_ids && vary.result.asset_ids.length > 0 && (
                    <Text variant="meta" tone="muted">
                      Made {vary.result.asset_ids.join(", ")}.
                    </Text>
                  )}
                </>
              )}
              {vary.error && <Text tone="muted">Not made: {vary.error}</Text>}
            </section>
          )}

          <AssetProjects d={d} />

          <section className="flex flex-col gap-1">
            <SectionLabel>Prompt</SectionLabel>
            <Text className="wrap-break-word">{d.prompt || "No prompt recorded."}</Text>
          </section>

          <KeyValueStrip
            density="compact"
            items={[
              { id: "provider", label: "Provider / model", value: [d.provider, d.model].filter(Boolean).join(" / ") || "unknown" },
              { id: "cost", label: "Cost", value: <CostBadge a={d} /> },
              { id: "created", label: "Created", value: when(d.created_at) },
              { id: "size", label: d.duration_s !== undefined && d.duration_s !== null ? "Duration" : "Size", value: dims(d) || "unknown" },
              { id: "file", label: "File", value: [d.format, bytes(d.bytes)].filter(Boolean).join(", ") },
              { id: "tool", label: "Made by", value: d.tool || "unknown" },
            ]}
          />
          {d.cost_note && <MetaLine items={[`Cost note: ${d.cost_note}`]} />}

          <KeyValueStrip
            density="compact"
            items={[
              { id: "job", label: "Job", value: d.job_id ? <Identifier>{d.job_id}</Identifier> : "none" },
              { id: "suite", label: "Suite", value: d.suite },
              { id: "license", label: "License note", value: d.license_note || "none" },
              { id: "ai", label: "AI generated", value: d.ai_generated === undefined ? "unknown" : d.ai_generated ? "yes" : "no" },
            ]}
          />

          {params.length > 0 && (
            <section className="flex flex-col gap-1">
              <SectionLabel>Request</SectionLabel>
              <KeyValueStrip
                density="compact"
                items={params.map(([k, v]) => ({ id: k, label: k, value: typeof v === "string" ? v : JSON.stringify(v) }))}
              />
            </section>
          )}

          <Lineage title="Made from" links={d.lineage.parents} empty="Nothing: it was made from a prompt." onOpen={onOpenLink} />
          <Lineage title="Made from it" links={d.lineage.children} empty="Nothing yet." onOpen={onOpenLink} />
        </div>
      </ScrollArea>
    </div>
  )
}

function SuiteBadges({ suites }: { suites: SuiteStatus[] }) {
  return (
    <span className="flex flex-wrap items-center gap-1.5">
      {suites.map((s) => {
        const st = STATE[s.state] ?? STATE.never
        return (
          <Badge key={s.suite} size="xs" tone={st.tone} dot title={s.error || undefined}>
            {s.suite} {s.present}
            {s.state !== "ok" ? `, ${st.label}` : ""}
          </Badge>
        )
      })}
    </span>
  )
}

function Library({ win, desk, api }: ViewProps) {
  const [query, setQuery] = useState("")
  const [q, setQ] = useState("")
  const [suite, setSuite] = useState(ALL)
  const [kind, setKind] = useState(ALL)
  const [provider, setProvider] = useState(ALL)
  // A project narrows the library to its assets, which the projects module knows.
  const [project, setProject] = useState(ALL)
  const [projects, setProjects] = useState<{ slug: string; name: string }[]>([])
  const [projectIDs, setProjectIDs] = useState<string[] | null>(null)
  const [sort, setSort] = useState("newest")
  const [limit, setLimit] = useState(PAGE)
  const [page, setPage] = useState<Page | null>(null)
  const [error, setError] = useState("")
  const [syncing, setSyncing] = useState(false)
  const initial = typeof win.args?.selected === "string" ? (win.args.selected as string) : ""
  const [selected, setSelected] = useState<{ suite: string; id: string } | null>(() => {
    const [s, i] = initial.split("/")
    return s && i ? { suite: s, id: i } : null
  })
  const [detail, setDetail] = useState<Detail | null>(null)
  const [detailError, setDetailError] = useState("")
  // Opened again on another asset (Create's "Show in Assets" reopens this window with new
  // args): follow it.
  useEffect(() => {
    const [s, i] = initial.split("/")
    if (s && i) setSelected({ suite: s, id: i })
  }, [initial])

  const root = useRef<HTMLDivElement>(null)
  const narrow = useWidth(root) < NARROW

  useEffect(() => {
    const t = setTimeout(() => setQ(query), 250)
    return () => clearTimeout(t)
  }, [query])
  useEffect(() => setLimit(PAGE), [q, suite, kind, provider, sort, project])
  useEffect(() => {
    getJSON<{ projects: { slug: string; name: string }[] }>("/api/m/projects/list?status=active").then(
      (r) => setProjects(r.projects ?? []),
      () => setProjects([]),
    )
  }, [])
  useEffect(() => {
    if (project === ALL) {
      setProjectIDs(null)
      return
    }
    let live = true
    getJSON<{ assets?: { suite: string; asset_id: string }[] }>(`/api/m/projects/project/${encodeURIComponent(project)}`).then(
      (d) => live && setProjectIDs((d.assets ?? []).map((a) => `${a.suite}/${a.asset_id}`)),
      () => live && setProjectIDs([]),
    )
    return () => {
      live = false
    }
  }, [project])

  const search = useMemo(() => {
    const p = new URLSearchParams({ sort, limit: String(limit) })
    if (q.trim()) p.set("q", q.trim())
    if (suite !== ALL) p.set("suite", suite)
    if (kind !== ALL) p.set("kind", kind)
    if (provider !== ALL) p.set("provider", provider)
    if (projectIDs) p.set("ids", projectIDs.join(","))
    return `search?${p}`
  }, [q, suite, kind, provider, sort, limit, projectIDs])

  const load = useCallback(() => {
    api.get<Page>(search).then(
      (p) => {
        setPage(p)
        setError("")
      },
      (e) => setError(message(e)),
    )
  }, [api, search])
  useEffect(load, [load])

  const loadDetail = useCallback(() => {
    if (!selected) {
      setDetail(null)
      return
    }
    api.get<Detail>(`asset/${encodeURIComponent(selected.suite)}/${encodeURIComponent(selected.id)}`).then(
      (d) => {
        setDetail(d)
        setDetailError("")
      },
      (e) => setDetailError(message(e)),
    )
  }, [api, selected])
  useEffect(loadDetail, [loadDetail])

  const refresh = useCallback(() => {
    load()
    loadDetail()
  }, [load, loadDetail])
  useEvent("assets.changed", refresh)
  useEvent("media.changed", refresh)

  useEffect(
    () => desk.report(win.id, { kind: "data", ref: selected ? `assets:${selected.suite}/${selected.id}` : "assets:library" }),
    [desk, win.id, selected],
  )

  const syncNow = () => {
    setSyncing(true)
    api.post("sync").then(
      () => {
        setSyncing(false)
        refresh()
      },
      (e) => {
        setSyncing(false)
        setError(message(e))
      },
    )
  }

  const providers = useMemo(() => {
    const seen = new Map<string, number>()
    for (const f of page?.providers ?? []) {
      if (suite !== ALL && f.suite !== suite) continue
      if (!f.value) continue
      seen.set(f.value, (seen.get(f.value) ?? 0) + f.count)
    }
    return [{ value: ALL, label: "Any provider" }, ...[...seen].sort((a, b) => b[1] - a[1]).map(([v, n]) => ({ value: v, label: `${v} (${n})` }))]
  }, [page, suite])
  const kinds = useMemo(() => {
    const seen = new Map<string, number>()
    for (const f of page?.kinds ?? []) {
      if (suite !== ALL && f.suite !== suite) continue
      if (!f.value) continue
      seen.set(f.value, (seen.get(f.value) ?? 0) + f.count)
    }
    return [{ value: ALL, label: "Any kind" }, ...[...seen].map(([v, n]) => ({ value: v, label: `${v} (${n})` }))]
  }, [page, suite])

  const select = (a: { suite: string; id: string }) => setSelected({ suite: a.suite, id: a.id })
  const showDetail = selected !== null
  const showGrid = !narrow || !showDetail

  let grid: ReactNode
  if (!page) {
    grid = <div className="flex h-full items-center justify-center p-6">{error ? <Text tone="muted">{error}</Text> : <Spinner />}</div>
  } else if (page.assets.length === 0) {
    const never = page.suites.every((s) => s.state === "never" || s.state === "syncing")
    grid = (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>{never ? "Reading the suites…" : "Nothing matches"}</EmptyTitle>
          <EmptyDescription>
            {never
              ? "The index is being built from the design and audio suites."
              : "Change the search or the filters. New assets show after the next sync."}
          </EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  } else {
    grid = (
      <div className="flex flex-col gap-3 p-3">
        <div className="grid grid-cols-[repeat(auto-fill,minmax(9.5rem,1fr))] gap-2">
          {page.assets.map((a) => (
            <Card key={`${a.suite}/${a.id}`} a={a} selected={selected?.suite === a.suite && selected?.id === a.id} onSelect={() => select(a)} />
          ))}
        </div>
        {page.assets.length < page.total && (
          <Button variant="outline" size="sm" className="self-center" onClick={() => setLimit((l) => l + PAGE)}>
            Show more ({page.total - page.assets.length} left)
          </Button>
        )}
      </div>
    )
  }

  return (
    <div ref={root} className="flex h-full min-h-0 flex-col">
      {showGrid && (
        <ViewHeader
          title="Assets"
          description={narrow ? undefined : "Everything the design and audio suites have made."}
          actions={[{ id: "sync", label: "Sync now", icon: <Icon name="refresh-cw" />, onSelect: syncNow, pending: syncing }]}
        >
          <Input
            controlSize="xs"
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search prompt, provider, model, id"
            aria-label="Search assets"
            className="w-56 max-w-full"
          />
          <FilterSelect
            label="Suite"
            value={suite}
            onChange={(v) => {
              setSuite(v)
              setKind(ALL)
              setProvider(ALL)
            }}
            items={[
              { value: ALL, label: "Both suites" },
              { value: "design", label: "Design" },
              { value: "audio", label: "Audio" },
            ]}
          />
          <FilterSelect label="Kind" value={kind} onChange={setKind} items={kinds} />
          <FilterSelect label="Provider" value={provider} onChange={setProvider} items={providers} />
          {projects.length > 0 && (
            <FilterSelect
              label="Project"
              value={project}
              onChange={setProject}
              items={[{ value: ALL, label: "Any project" }, ...projects.map((p) => ({ value: p.slug, label: p.name }))]}
            />
          )}
          <FilterSelect
            label="Sort"
            value={sort}
            onChange={setSort}
            items={[
              { value: "newest", label: "Newest" },
              { value: "oldest", label: "Oldest" },
              { value: "cost", label: "Cost" },
            ]}
          />
        </ViewHeader>
      )}
      {showGrid && page && (
        <div className="flex flex-wrap items-center gap-2 px-3 py-1.5">
          <SuiteBadges suites={page.suites} />
          <Text variant="meta" tone="muted">
            {page.total} {page.total === 1 ? "asset" : "assets"}
          </Text>
          {page.suites
            .filter((s) => s.state === "down" && s.error)
            .map((s) => (
              <Text key={s.suite} variant="meta" tone="muted" className="min-w-0 truncate" title={s.error}>
                {s.suite}: {s.error}
              </Text>
            ))}
        </div>
      )}
      <div className="flex min-h-0 flex-1">
        {showGrid && <ScrollArea className="min-h-0 min-w-0 flex-1">{grid}</ScrollArea>}
        {showDetail && !narrow && <Separator orientation="vertical" />}
        {showDetail && (
          <aside className={narrow ? "min-h-0 w-full" : "min-h-0 w-96 shrink-0"} aria-label="Asset detail">
            {detail && detail.id === selected?.id ? (
              <DetailPane
                d={detail}
                narrow={narrow}
                onBack={() => setSelected(null)}
                onOpenLink={(l) => l.indexed && select(l)}
                api={api}
                desk={desk}
              />
            ) : (
              <div className="flex h-full items-center justify-center p-6">
                {detailError ? <Text tone="muted">{detailError}</Text> : <Spinner />}
              </div>
            )}
          </aside>
        )}
      </div>
    </div>
  )
}

export default { views: { "assets/library": Library } } satisfies ModuleWeb
