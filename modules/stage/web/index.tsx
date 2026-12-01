// The Stage view (stage/main): scripted demos of Studio. The scenarios (and the built-in
// examples, to duplicate) beside the selected one: its script (title, description, width and
// the steps as a JSON block, checked as you type by the validate route, with the step reference
// beside it) and its recordings (each run's status, the video with its steps at their times,
// click to seek, the error, Open in Viewer, Download). At a narrow width one pane shows at a
// time.
//
// It reads this module's routes only (scenarios, validate, run, runs, run/{id}, the file route).
// A run plays in a disposable Studio on the server; this page only asks for it and shows it.
import { Icon, type ModuleWeb, useEvent, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Badge, type BadgeTone } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from "@/components/ui/collapsible"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { IconButton } from "@/components/ui/icon-button"
import { Identifier } from "@/components/ui/identifier"
import { Input } from "@/components/ui/input"
import { Item, ItemContent, ItemDescription, ItemTitle } from "@/components/ui/item"
import { Label } from "@/components/ui/label"
import { MetaLine } from "@/components/ui/meta-line"
import { ScrollArea } from "@/components/ui/scroll-area"
import { SectionLabel } from "@/components/ui/section-label"
import { Separator } from "@/components/ui/separator"
import { Spinner } from "@/components/ui/spinner"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Text } from "@/components/ui/text"
import { Textarea } from "@/components/ui/textarea"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { ViewHeader } from "@/components/ui/view-header"

// ---- what the routes return ----------------------------------------------------------------

type Step = { op: string } & Record<string, unknown>

interface Scenario {
  id: string
  title: string
  description: string
  width: number
  steps: Step[]
  created_by: "owner" | "agent"
  created_at: string
  updated_at: string
}

interface Example {
  id: string
  title: string
  description: string
  width: number
  steps: Step[]
}

interface ScenarioList {
  scenarios: Scenario[]
  examples: Example[]
  disposable: boolean
}

interface StepError {
  step: number
  field?: string
  message: string
}

interface Validation {
  ok: boolean
  errors: StepError[]
  count: number
  estimate_ms: number
}

type Status = "queued" | "running" | "done" | "failed" | "cancelled"

interface StepResult {
  n: number
  t_ms: number
  end_ms: number
  ok: boolean
  error?: string
  step: Step
}

interface Report {
  steps_total: number
  steps: StepResult[]
  duration_ms: number
  error?: string
}

interface Run {
  id: string
  scenario_id: string
  scenario: { title: string; width: number; steps: Step[] }
  width: number
  height: number
  status: Status
  created_by: string
  created_at: string
  started_at?: string
  finished_at?: string
  duration_ms: number
  error?: string
  video_url?: string
  steps_url?: string
  poster_url?: string
  elapsed_ms?: number
  report?: Report
}

// ---- helpers ---------------------------------------------------------------------------------

const NARROW = 760
const WIDE_EDITOR = 900
const ALL = "all"
const enc = encodeURIComponent
const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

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

/** A second count as m:ss.t */
function clock(ms: number): string {
  const s = Math.max(0, ms) / 1000
  const m = Math.floor(s / 60)
  return `${m}:${(s - m * 60).toFixed(1).padStart(4, "0")}`
}

function seconds(ms: number): string {
  return `${Math.round(ms / 1000)} s`
}

/** The steps as the editor shows them: one step a line. */
function formatSteps(steps: Step[]): string {
  if (!steps.length) return "[]"
  return `[\n${steps.map((s) => `  ${JSON.stringify(s)}`).join(",\n")}\n]`
}

const STARTER: Step[] = [
  { op: "caption", text: "What this demo shows", ms: 3000 },
  { op: "open", view: "create" },
  { op: "wait", ms: 2000 },
]

const STATUS_TONE: Record<Status, BadgeTone> = { queued: "neutral", running: "info", done: "success", failed: "destructive", cancelled: "warning" }

/** A step in a line: its op and what it acts on. */
function stepLine(s: Step): string {
  const v = (k: string) => (typeof s[k] === "string" || typeof s[k] === "number" ? String(s[k]) : "")
  switch (s.op) {
    case "open":
      return v("view")
    case "click":
    case "point":
      return v("text") ? `"${v("text")}"` : v("label") ? `label "${v("label")}"` : v("selector")
    case "type":
      return `"${v("text")}" into ${v("label") ? `"${v("label")}"` : v("selector")}`
    case "key":
      return v("key")
    case "wait":
      return `${v("ms")} ms`
    case "wait_text":
      return `"${v("text")}"`
    case "caption":
      return `"${v("text")}" · ${v("ms")} ms`
    case "scroll":
      return v("to") || `to "${v("text")}"`
    case "api":
      return `${v("method")} ${v("path")}`
  }
  return ""
}

const REFERENCE: { op: string; shape: string; what: string }[] = [
  { op: "open", shape: "{view, args?}", what: "Open a view by id: create, projects, assets, notes, stage…" },
  { op: "click", shape: "{text | label | selector}", what: "Click what shows the text, has the label, or matches the CSS selector (last resort)." },
  { op: "type", shape: "{label | selector, text}", what: "Type into a field, replacing what it holds." },
  { op: "key", shape: "{key}", what: "Press a key: Enter, Escape, Tab, ArrowDown, Control+k…" },
  { op: "wait", shape: "{ms}", what: "Pause, up to 10000 ms." },
  { op: "wait_text", shape: "{text, timeout_ms?}", what: "Wait until the text shows, up to 15000 ms." },
  { op: "caption", shape: "{text, ms}", what: "A caption bar for 500 to 10000 ms; the next steps play under it." },
  { op: "point", shape: "{text | label}", what: "Ring the target for 1.2 s." },
  { op: "scroll", shape: "{to: top | bottom} or {text}", what: "Scroll the main area, or to the text." },
  { op: "api", shape: "{method, path, body?}", what: "Seed data in the disposable Studio: GET, POST or PUT under /api/. Never generation or settings." },
]

function StepReference() {
  return (
    <div className="flex flex-col gap-2">
      {REFERENCE.map((r) => (
        <div key={r.op} className="flex flex-col gap-0.5">
          <Text variant="chrome">
            <Identifier>{r.op}</Identifier> <Text variant="meta" tone="muted">{r.shape}</Text>
          </Text>
          <Text variant="meta" tone="muted">
            {r.what}
          </Text>
        </div>
      ))}
      <Text variant="meta" tone="muted">
        At most 60 steps. Each step has a timeout; a failed step ends the run and keeps the video so far.
      </Text>
    </div>
  )
}

// ---- the list ----------------------------------------------------------------------------------

type Selection = { kind: "scenario"; id: string } | { kind: "example"; id: string } | { kind: "new" } | { kind: "all" } | null

function selectionOf(args: Record<string, unknown> | undefined): Selection {
  const s = typeof args?.scenario === "string" ? (args.scenario as string) : ""
  if (s === ALL) return { kind: "all" }
  if (s.startsWith("example:")) return { kind: "example", id: s }
  if (s) return { kind: "scenario", id: s }
  return null
}

function argOf(sel: Selection): string {
  if (!sel) return ""
  if (sel.kind === "all") return ALL
  if (sel.kind === "scenario" || sel.kind === "example") return sel.id
  return ""
}

function ScenarioList({
  list,
  sel,
  onSelect,
  onNew,
}: {
  list: ScenarioList
  sel: Selection
  onSelect: (s: Selection) => void
  onNew: () => void
}) {
  const is = (kind: string, id?: string) => sel?.kind === kind && (id === undefined || ("id" in sel && sel.id === id))
  return (
    <div className="flex flex-col gap-3 p-2">
      <section className="flex flex-col gap-1">
        <div className="px-1">
          <SectionLabel trailing={<Text variant="meta" tone="muted">{list.scenarios.length}</Text>}>Scenarios</SectionLabel>
        </div>
        {list.scenarios.length === 0 ? (
          <div className="flex flex-col gap-2 px-1">
            <Text variant="meta" tone="muted">
              None yet. A scenario is a short list of steps: open a view, caption it, point at what matters, click through. Duplicate an example below, or start
              one.
            </Text>
            <Button size="xs" variant="outline" className="self-start" onClick={onNew}>
              <Icon name="plus" />
              New scenario
            </Button>
          </div>
        ) : (
          list.scenarios.map((s) => (
            <Item key={s.id} as="button" size="dense" selected={is("scenario", s.id)} onClick={() => onSelect({ kind: "scenario", id: s.id })} title={s.description || s.title}>
              <ItemContent className="min-w-0">
                <ItemTitle className="w-full min-w-0">
                  <span className="min-w-0 flex-1 truncate">{s.title}</span>
                  <Badge size="xs" variant="outline">
                    {s.width === 390 ? "phone" : "desktop"}
                  </Badge>
                </ItemTitle>
                <ItemDescription className="w-full min-w-0 truncate">
                  {s.steps.length} steps · by {s.created_by}
                </ItemDescription>
              </ItemContent>
            </Item>
          ))
        )}
      </section>
      <section className="flex flex-col gap-1">
        <div className="px-1">
          <SectionLabel>Examples</SectionLabel>
        </div>
        {list.examples.map((e) => (
          <Item key={e.id} as="button" size="dense" selected={is("example", e.id)} onClick={() => onSelect({ kind: "example", id: e.id })} title={e.description}>
            <ItemContent className="min-w-0">
              <ItemTitle className="w-full min-w-0">
                <span className="min-w-0 flex-1 truncate">{e.title}</span>
                <Badge size="xs" variant="outline">
                  {e.width === 390 ? "phone" : "desktop"}
                </Badge>
              </ItemTitle>
              <ItemDescription className="w-full min-w-0 truncate">Built in · duplicate to edit and run</ItemDescription>
            </ItemContent>
          </Item>
        ))}
      </section>
      <section className="flex flex-col gap-1">
        <Item as="button" size="dense" selected={is("all")} onClick={() => onSelect({ kind: "all" })}>
          <ItemContent className="min-w-0">
            <ItemTitle>All recordings</ItemTitle>
            <ItemDescription>Every run, saved scenarios and inline ones</ItemDescription>
          </ItemContent>
        </Item>
      </section>
    </div>
  )
}

// ---- the script --------------------------------------------------------------------------------

interface Draft {
  title: string
  description: string
  width: number
  steps: string
}

function draftOf(s: { title: string; description: string; width: number; steps: Step[] }): Draft {
  return { title: s.title, description: s.description, width: s.width, steps: formatSteps(s.steps) }
}

/** The draft checked by the validate route as it is edited; JSON errors are told here. */
function useValidation(api: ViewProps["api"], d: Draft): { v: Validation | null; parsed: unknown; jsonError: string } {
  const [v, setV] = useState<Validation | null>(null)
  const { parsed, jsonError } = useMemo(() => {
    try {
      return { parsed: JSON.parse(d.steps) as unknown, jsonError: "" }
    } catch (e) {
      return { parsed: undefined, jsonError: message(e) }
    }
  }, [d.steps])
  useEffect(() => {
    if (jsonError) {
      setV(null)
      return
    }
    let live = true
    const t = setTimeout(() => {
      api.post<Validation>("validate", { title: d.title || "untitled", description: d.description, width: d.width, steps: parsed }).then(
        (x) => live && setV(x),
        (e) => live && setV({ ok: false, errors: [{ step: 0, message: message(e) }], count: 0, estimate_ms: 0 }),
      )
    }, 300)
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [api, d.title, d.description, d.width, parsed, jsonError])
  return { v, parsed, jsonError }
}

function Problems({ v, jsonError }: { v: Validation | null; jsonError: string }) {
  if (jsonError) {
    return (
      <Text variant="meta" role="status">
        <Badge size="xs" tone="destructive">
          JSON
        </Badge>{" "}
        {jsonError}
      </Text>
    )
  }
  if (!v) return <Spinner />
  if (v.ok) {
    return (
      <Text variant="meta" tone="muted" role="status">
        <Badge size="xs" tone="success" dot>
          valid
        </Badge>{" "}
        {v.count} {v.count === 1 ? "step" : "steps"}, about {seconds(v.estimate_ms)} recorded
      </Text>
    )
  }
  return (
    <div className="flex flex-col gap-1" role="status">
      {v.errors.map((e) => (
        <Text key={`${e.step}-${e.field}-${e.message}`} variant="meta">
          <Badge size="xs" tone="destructive">
            {e.step > 0 ? `step ${e.step}` : e.field || "steps"}
          </Badge>{" "}
          {e.step > 0 && e.field ? <Identifier>{e.field}</Identifier> : null} {e.message}
        </Text>
      ))}
    </div>
  )
}

function Script({
  d,
  setD,
  readOnly,
  wide,
  v,
  jsonError,
}: {
  d: Draft
  setD: (d: Draft) => void
  readOnly: boolean
  wide: boolean
  v: Validation | null
  jsonError: string
}) {
  const editor = (
    <div className="flex min-w-0 flex-1 flex-col gap-1.5">
      <Label htmlFor="stage-steps">Steps</Label>
      <Textarea
        id="stage-steps"
        rows={16}
        spellCheck={false}
        value={d.steps}
        readOnly={readOnly}
        onChange={(e) => setD({ ...d, steps: e.target.value })}
        aria-invalid={Boolean(jsonError) || (v ? !v.ok : undefined)}
        aria-describedby="stage-steps-check"
        className="max-h-[28rem] min-h-48 overflow-auto"
      />
      <div id="stage-steps-check">{!readOnly && <Problems v={v} jsonError={jsonError} />}</div>
    </div>
  )
  return (
    <div className="flex flex-col gap-4 p-3">
      <div className="flex flex-wrap items-end gap-3">
        <div className="flex min-w-48 flex-1 flex-col gap-1.5">
          <Label htmlFor="stage-title">Title</Label>
          <Input id="stage-title" value={d.title} readOnly={readOnly} onChange={(e) => setD({ ...d, title: e.target.value })} placeholder="Tour of Create" />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label>Size</Label>
          <ToggleGroup
            size="sm"
            spacing={0}
            variant="outline"
            value={[String(d.width)]}
            disabled={readOnly}
            onValueChange={(x: string[]) => x[0] && setD({ ...d, width: Number(x[0]) })}
            aria-label="Recording size"
          >
            <ToggleGroupItem value="1280" aria-label="Desktop, 1280 by 800">
              <Icon name="monitor" />
              1280
            </ToggleGroupItem>
            <ToggleGroupItem value="390" aria-label="Phone, 390 by 844">
              <Icon name="smartphone" />
              390
            </ToggleGroupItem>
          </ToggleGroup>
        </div>
      </div>
      <div className="flex flex-col gap-1.5">
        <Label htmlFor="stage-description">Description</Label>
        <Textarea
          id="stage-description"
          rows={2}
          value={d.description}
          readOnly={readOnly}
          onChange={(e) => setD({ ...d, description: e.target.value })}
          placeholder="What the demo shows, for people"
        />
      </div>
      {wide ? (
        <div className="flex items-start gap-4">
          {editor}
          <aside className="flex w-72 shrink-0 flex-col gap-2" aria-label="Step reference">
            <SectionLabel>Step reference</SectionLabel>
            <StepReference />
          </aside>
        </div>
      ) : (
        <>
          {editor}
          <Collapsible>
            <CollapsibleTrigger render={<Button size="xs" variant="ghost" className="self-start" />}>
              <Icon name="book-open" />
              Step reference
            </CollapsibleTrigger>
            <CollapsibleContent>
              <div className="pt-2">
                <StepReference />
              </div>
            </CollapsibleContent>
          </Collapsible>
        </>
      )}
    </div>
  )
}

// ---- the recordings ----------------------------------------------------------------------------

function StatusBadge({ r, now }: { r: Run; now: number }) {
  const started = r.started_at ? Date.parse(r.started_at) : 0
  const label = r.status === "running" && started ? `running ${Math.max(0, Math.round((now - started) / 1000))} s` : r.status
  return (
    <Badge size="xs" tone={STATUS_TONE[r.status]} dot={r.status === "running" || r.status === "queued"}>
      {label}
    </Badge>
  )
}

function RunRow({ r, selected, now, onSelect, showTitle }: { r: Run; selected: boolean; now: number; onSelect: () => void; showTitle: boolean }) {
  return (
    <Item as="button" size="dense" selected={selected} onClick={onSelect}>
      <ItemContent className="min-w-0">
        <ItemTitle className="w-full min-w-0">
          <span className="min-w-0 flex-1 truncate">{showTitle ? r.scenario.title : new Date(r.created_at).toLocaleString()}</span>
          <StatusBadge r={r} now={now} />
        </ItemTitle>
        <ItemDescription className="w-full min-w-0 truncate">
          {[showTitle ? new Date(r.created_at).toLocaleString() : "", r.duration_ms ? clock(r.duration_ms) : "", r.width === 390 ? "390×844" : "1280×800", r.error ?? ""]
            .filter(Boolean)
            .join(" · ")}
        </ItemDescription>
      </ItemContent>
    </Item>
  )
}

function RunDetail({ id, api, now, onBack, narrow }: { id: string; api: ViewProps["api"]; now: number; onBack?: () => void; narrow: boolean }) {
  const [r, setR] = useState<Run | null>(null)
  const [err, setErr] = useState("")
  const [note, setNote] = useState("")
  const [busy, setBusy] = useState(false)
  const video = useRef<HTMLVideoElement>(null)
  const load = useCallback(() => {
    api.get<Run>(`run/${enc(id)}`).then(
      (x) => {
        setR(x)
        setErr("")
      },
      (e) => setErr(message(e)),
    )
  }, [api, id])
  useEffect(load, [load])
  useEvent("stage.changed", (e: { data?: { run?: string } }) => {
    if (!e.data?.run || e.data.run === id) load()
  })
  useEffect(() => setNote(""), [id])

  if (!r) return <div className="flex items-center justify-center p-6">{err ? <Text tone="muted">{err}</Text> : <Spinner />}</div>
  const seek = (ms: number) => {
    const v = video.current
    if (!v) return
    v.currentTime = ms / 1000
    void v.play().catch(() => {})
  }
  const act = async (what: () => Promise<unknown>, done?: string) => {
    setBusy(true)
    setNote("")
    try {
      await what()
      if (done) setNote(done)
    } catch (e) {
      setNote(message(e))
    }
    setBusy(false)
  }
  const download = () => {
    if (!r.video_url) return
    const a = document.createElement("a")
    a.href = `${r.video_url}?download=1`
    a.download = `stage-${r.id}.mp4`
    a.click()
  }
  const live = r.status === "queued" || r.status === "running"
  const played = r.report?.steps ?? []
  const notPlayed = (r.report?.steps_total ?? 0) - played.length
  return (
    <div className="flex flex-col gap-3">
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {onBack && <IconButton label="Back to the recordings" icon={<Icon name="arrow-left" />} onClick={onBack} />}
        <Text variant="title" className="min-w-0 flex-1 truncate">
          {r.scenario.title}
        </Text>
        <StatusBadge r={r} now={now} />
      </div>
      <MetaLine
        items={[
          new Date(r.created_at).toLocaleString(),
          r.width === 390 ? "390×844" : "1280×800",
          r.duration_ms ? clock(r.duration_ms) : "",
          `by ${r.created_by}`,
          <Identifier key="id">{r.id}</Identifier>,
        ].filter(Boolean)}
      />
      {live && (
        <div className="flex flex-wrap items-center gap-2">
          <Spinner />
          <Text tone="muted" className="min-w-0 flex-1">
            {r.status === "queued" ? "Waiting for the run before it." : "Recording in a disposable Studio. Nothing here is touched; nothing is generated or spent."}
          </Text>
          <Button size="sm" variant="outline" disabled={busy} onClick={() => void act(() => api.post(`run/${enc(r.id)}/cancel`))}>
            <Icon name="square" />
            Cancel
          </Button>
        </div>
      )}
      {r.error && (
        <Text role="alert">
          <Badge size="xs" tone="destructive">
            {r.status === "cancelled" ? "cancelled" : "error"}
          </Badge>{" "}
          {r.error}
        </Text>
      )}
      {r.video_url ? (
        <video
          ref={video}
          controls
          preload="metadata"
          src={r.video_url}
          poster={r.poster_url}
          aria-label={`Recording of ${r.scenario.title}`}
          className={r.width === 390 ? "max-h-[32rem] w-full object-contain" : "max-h-[36rem] w-full object-contain"}
        />
      ) : (
        !live && (
          <Text variant="meta" tone="muted">
            No video: the run ended before it recorded.
          </Text>
        )
      )}
      {!live && (
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" variant="outline" disabled={!r.video_url || busy} onClick={() => void act(() => api.post(`run/${enc(r.id)}/open`), "Opened in the Viewer.")}>
            <Icon name="scan-search" />
            Open in Viewer
          </Button>
          <Button size="sm" variant="outline" disabled={!r.video_url} onClick={download}>
            <Icon name="download" />
            Download
          </Button>
          {note && (
            <Text variant="meta" tone="muted" role="status">
              {note}
            </Text>
          )}
        </div>
      )}
      {played.length > 0 && (
        <section className="flex flex-col gap-1">
          <SectionLabel trailing={<Text variant="meta" tone="muted">click to seek</Text>}>Steps</SectionLabel>
          {played.map((s) => (
            <Item key={s.n} as="button" size="dense" onClick={() => seek(s.t_ms)} disabled={!r.video_url} title={s.error || JSON.stringify(s.step)}>
              <ItemContent className="min-w-0">
                <ItemTitle className="w-full min-w-0">
                  <span className="shrink-0 tabular-nums">{clock(s.t_ms)}</span>
                  <Identifier>{s.step.op}</Identifier>
                  <span className="min-w-0 flex-1 truncate">{stepLine(s.step)}</span>
                  {!s.ok && (
                    <Badge size="xs" tone="destructive">
                      failed
                    </Badge>
                  )}
                </ItemTitle>
                {s.error && <ItemDescription className={narrow ? "w-full min-w-0" : "w-full min-w-0 truncate"}>{s.error}</ItemDescription>}
              </ItemContent>
            </Item>
          ))}
          {notPlayed > 0 && (
            <Text variant="meta" tone="muted" className="px-2">
              {notPlayed} {notPlayed === 1 ? "step" : "steps"} after it did not play.
            </Text>
          )}
        </section>
      )}
    </div>
  )
}

function Recordings({
  runs,
  api,
  now,
  runId,
  setRunId,
  narrow,
  showTitle,
  empty,
}: {
  runs: Run[] | null
  api: ViewProps["api"]
  now: number
  runId: string
  setRunId: (id: string) => void
  narrow: boolean
  showTitle: boolean
  empty: ReactNode
}) {
  if (!runs) return <div className="flex items-center justify-center p-6"><Spinner /></div>
  if (runs.length === 0) return <div className="p-3">{empty}</div>
  const selected = runs.find((r) => r.id === runId)?.id ?? (narrow ? "" : runs[0].id)
  const list = (
    <div className="flex flex-col gap-1">
      {runs.map((r) => (
        <RunRow key={r.id} r={r} now={now} selected={r.id === selected} onSelect={() => setRunId(r.id)} showTitle={showTitle} />
      ))}
    </div>
  )
  if (narrow) {
    return <div className="flex flex-col gap-3 p-3">{selected ? <RunDetail id={selected} api={api} now={now} onBack={() => setRunId("")} narrow /> : list}</div>
  }
  return (
    <div className="flex flex-col gap-4 p-3">
      {selected && <RunDetail id={selected} api={api} now={now} narrow={false} />}
      <section className="flex flex-col gap-1">
        <SectionLabel trailing={<Text variant="meta" tone="muted">{runs.length}</Text>}>Recordings</SectionLabel>
        {list}
      </section>
    </div>
  )
}

// ---- the view ----------------------------------------------------------------------------------

function Stage({ win, desk, api }: ViewProps) {
  const [list, setList] = useState<ScenarioList | null>(null)
  const [error, setError] = useState("")
  const [sel, setSel] = useState<Selection>(() => selectionOf(win.args))
  const [tab, setTab] = useState<string>(typeof win.args?.tab === "string" ? (win.args.tab as string) : "script")
  const [runId, setRunId] = useState<string>(typeof win.args?.run === "string" ? (win.args.run as string) : "")
  const [runs, setRuns] = useState<Run[] | null>(null)
  const [draft, setDraft] = useState<Draft>({ title: "", description: "", width: 1280, steps: formatSteps(STARTER) })
  const [base, setBase] = useState<Draft | null>(null) // the saved state of the draft
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState("")
  const [now, setNow] = useState(Date.now())

  const root = useRef<HTMLDivElement>(null)
  const width = useWidth(root)
  const narrow = width > 0 && width < NARROW
  const wideEditor = width - (narrow ? 0 : 256) >= WIDE_EDITOR

  // The agent or the owner reopened the window on another scenario or run: follow it.
  const argScenario = typeof win.args?.scenario === "string" ? (win.args.scenario as string) : ""
  const argRun = typeof win.args?.run === "string" ? (win.args.run as string) : ""
  useEffect(() => {
    if (argScenario) setSel(selectionOf({ scenario: argScenario }))
  }, [argScenario])
  useEffect(() => {
    if (argRun) {
      setRunId(argRun)
      setTab("recordings")
    }
  }, [argRun])

  const loadList = useCallback(() => {
    api.get<ScenarioList>("scenarios").then(
      (l) => {
        setList(l)
        setError("")
      },
      (e) => setError(message(e)),
    )
  }, [api])
  useEffect(loadList, [loadList])

  const scenario = sel?.kind === "scenario" ? list?.scenarios.find((s) => s.id === sel.id) : undefined
  const example = sel?.kind === "example" ? list?.examples.find((e) => e.id === sel.id) : undefined
  const runsKey = sel?.kind === "all" ? ALL : sel?.kind === "scenario" ? sel.id : ""

  // The draft follows the selection.
  const selKey = sel ? `${sel.kind}:${"id" in sel ? sel.id : ""}` : ""
  const source = scenario ?? example
  const sourceStamp = scenario?.updated_at ?? example?.id ?? ""
  useEffect(() => {
    setNote("")
    if (sel?.kind === "new") {
      const d = { title: "", description: "", width: 1280, steps: formatSteps(STARTER) }
      setDraft(d)
      setBase(null)
    } else if (source) {
      const d = draftOf(source)
      setDraft(d)
      setBase(d)
    }
  }, [selKey, sourceStamp])

  const loadRuns = useCallback(() => {
    if (!runsKey) {
      setRuns(null)
      return
    }
    api.get<{ runs: Run[] }>(runsKey === ALL ? "runs?limit=100" : `runs?scenario=${enc(runsKey)}`).then(
      (x) => setRuns(x.runs),
      () => setRuns([]),
    )
  }, [api, runsKey])
  useEffect(loadRuns, [loadRuns])
  useEvent("stage.changed", () => {
    loadList()
    loadRuns()
  })

  const anyLive = (runs ?? []).some((r) => r.status === "running" || r.status === "queued")
  useEffect(() => {
    if (!anyLive) return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [anyLive])

  useEffect(() => {
    const ref = runId && tab === "recordings" ? `stage:run:${runId}` : sel && "id" in sel ? `stage:scenario:${sel.id}` : "stage:scenarios"
    desk.report(win.id, { kind: "data", ref })
  }, [desk, win.id, sel, runId, tab])

  const select = (s: Selection) => {
    setSel(s)
    setRunId("")
    setTab(s?.kind === "all" ? "recordings" : "script")
    void desk.setArgs(win.id, { scenario: argOf(s) })
  }

  const readOnly = sel?.kind === "example"
  const dirty = !readOnly && (base === null ? sel?.kind === "new" : JSON.stringify(draft) !== JSON.stringify(base))
  useEffect(() => desk.setDirty(win.id, dirty), [desk, win.id, dirty])
  const { v, parsed, jsonError } = useValidation(api, draft)
  const valid = Boolean(v?.ok) && !jsonError && draft.title.trim() !== ""

  const act = async (what: () => Promise<void>) => {
    setBusy(true)
    setNote("")
    try {
      await what()
    } catch (e) {
      setNote(message(e))
    }
    setBusy(false)
  }
  const saveDraft = async (): Promise<Scenario> => {
    const body: Record<string, unknown> = { title: draft.title, description: draft.description, width: draft.width, steps: parsed }
    if (sel?.kind === "scenario") body.id = sel.id
    const s = await api.post<Scenario>("scenarios", body)
    const d = draftOf(s)
    setBase(d)
    setDraft(d)
    loadList()
    if (sel?.kind !== "scenario" || sel.id !== s.id) {
      setSel({ kind: "scenario", id: s.id })
      void desk.setArgs(win.id, { scenario: s.id })
    }
    return s
  }
  const save = () =>
    act(async () => {
      await saveDraft()
      setNote("Saved.")
    })
  const run = () =>
    act(async () => {
      const s = dirty || sel?.kind !== "scenario" ? await saveDraft() : scenario
      if (!s) return
      const r = await api.post<Run>("run", { scenario_id: s.id })
      setRunId(r.id)
      setTab("recordings")
      loadRuns()
    })
  const duplicate = (from: { title: string; description: string; width: number; steps: Step[] }) =>
    act(async () => {
      const s = await api.post<Scenario>("scenarios", { title: from.title, description: from.description, width: from.width, steps: from.steps })
      loadList()
      select({ kind: "scenario", id: s.id })
    })
  const remove = () =>
    act(async () => {
      if (sel?.kind !== "scenario") return
      const ok = await desk.confirm({ title: `Delete "${draft.title}"?`, message: "Its recordings stay under All recordings.", confirmLabel: "Delete", danger: true })
      if (!ok) return
      await api.del(`scenario/${enc(sel.id)}`)
      loadList()
      select(null)
    })

  const showList = !narrow || !sel
  const showMain = !narrow || Boolean(sel)

  let main: ReactNode
  if (!sel) {
    main = (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>Record a demo of Studio</EmptyTitle>
          <EmptyDescription>
            A scenario is a short script: open a view, caption it, point at what matters, click through. Run records it as a video in a disposable Studio of
            its own (throwaway data, nothing generated or spent), with the time of each step. Pick a scenario, duplicate an example, or ask the agent (the
            director) to write one from a brief.
          </EmptyDescription>
        </EmptyHeader>
        <Button size="sm" onClick={() => select({ kind: "new" })}>
          <Icon name="plus" />
          New scenario
        </Button>
      </Empty>
    )
  } else if (sel.kind === "all") {
    main = (
      <ScrollArea className="min-h-0 flex-1">
        <Recordings
          runs={runs}
          api={api}
          now={now}
          runId={runId}
          setRunId={setRunId}
          narrow={narrow}
          showTitle
          empty={<Text tone="muted">No recordings yet. Run a scenario and it shows here.</Text>}
        />
      </ScrollArea>
    )
  } else if ((sel.kind === "scenario" && !scenario) || (sel.kind === "example" && !example)) {
    main = <div className="flex h-full items-center justify-center p-6">{list ? <Text tone="muted">No such scenario.</Text> : <Spinner />}</div>
  } else {
    const title = sel.kind === "new" ? "New scenario" : draft.title || "Untitled"
    main = (
      <Tabs value={tab} onValueChange={(t) => setTab(String(t))} className="flex min-h-0 flex-1 flex-col">
        <div className="flex min-w-0 flex-wrap items-center gap-2 px-3 py-2">
          {narrow && <IconButton label="Back to the scenarios" icon={<Icon name="arrow-left" />} onClick={() => select(null)} />}
          <Text variant="title" className="min-w-0 flex-1 truncate">
            {title}
          </Text>
          {readOnly ? (
            <Button size="sm" disabled={busy || !example} onClick={() => example && void duplicate(example)}>
              <Icon name="copy" />
              Duplicate
            </Button>
          ) : (
            <>
              {(dirty || sel.kind === "new") && (
                <Button size="sm" variant="outline" disabled={busy || !valid} onClick={() => void save()}>
                  <Icon name="save" />
                  Save
                </Button>
              )}
              <Button size="sm" disabled={busy || !valid || list?.disposable} onClick={() => void run()} title={list?.disposable ? "A disposable instance does not record." : undefined}>
                {busy ? <Spinner /> : <Icon name="clapperboard" />}
                Run
              </Button>
              {sel.kind === "scenario" && (
                <>
                  <IconButton label="Duplicate" icon={<Icon name="copy" />} disabled={busy} onClick={() => scenario && void duplicate({ ...scenario, title: `${scenario.title} (copy)` })} />
                  <IconButton label="Delete" icon={<Icon name="trash" />} disabled={busy} onClick={() => void remove()} />
                </>
              )}
            </>
          )}
        </div>
        {note && (
          <Text variant="meta" tone="muted" role="status" className="px-3 pb-2">
            {note}
          </Text>
        )}
        <div className="px-3">
          <TabsList variant="line">
            <TabsTrigger value="script">Script</TabsTrigger>
            <TabsTrigger value="recordings" disabled={sel.kind !== "scenario"}>
              Recordings{runs && runs.length > 0 ? ` (${runs.length})` : ""}
            </TabsTrigger>
          </TabsList>
        </div>
        <Separator />
        <TabsContent value="script" className="min-h-0 flex-1">
          <ScrollArea className="h-full">
            {readOnly && (
              <Text variant="meta" tone="muted" className="block px-3 pt-3">
                A built-in example. Duplicate it to edit and run your own copy.
              </Text>
            )}
            <Script d={draft} setD={setDraft} readOnly={readOnly} wide={wideEditor} v={v} jsonError={jsonError} />
          </ScrollArea>
        </TabsContent>
        <TabsContent value="recordings" className="min-h-0 flex-1">
          <ScrollArea className="h-full">
            <Recordings
              runs={runs}
              api={api}
              now={now}
              runId={runId}
              setRunId={setRunId}
              narrow={narrow}
              showTitle={false}
              empty={
                <Empty>
                  <EmptyHeader>
                    <EmptyTitle>No recordings yet</EmptyTitle>
                    <EmptyDescription>
                      Run plays the script in a disposable Studio in headless Chrome at {draft.width === 390 ? "390×844" : "1280×800"} and records it
                      {v?.ok ? `, about ${seconds(v.estimate_ms)}` : ""}. A failed step ends the run and keeps the video so far.
                    </EmptyDescription>
                  </EmptyHeader>
                </Empty>
              }
            />
          </ScrollArea>
        </TabsContent>
      </Tabs>
    )
  }

  return (
    <div ref={root} className="flex h-full min-h-0 flex-col">
      {showList && (
        <ViewHeader
          title="Stage"
          description={narrow ? undefined : "Scripted demos of Studio, recorded in a disposable Studio: nothing here is touched, nothing is generated or spent."}
          primaryAction={{ id: "new", label: "New scenario", icon: <Icon name="plus" />, onSelect: () => select({ kind: "new" }) }}
        />
      )}
      {list?.disposable && (
        <Text variant="meta" tone="muted" className="px-3 py-1">
          This is a disposable instance Stage started: it does not record.
        </Text>
      )}
      <div className="flex min-h-0 flex-1">
        {showList && (
          <ScrollArea className={narrow ? "min-h-0 w-full" : "min-h-0 w-64 shrink-0"}>
            {list ? (
              <ScenarioList list={list} sel={sel} onSelect={select} onNew={() => select({ kind: "new" })} />
            ) : (
              <div className="flex items-center justify-center p-6">{error ? <Text tone="muted">{error}</Text> : <Spinner />}</div>
            )}
          </ScrollArea>
        )}
        {showList && showMain && <Separator orientation="vertical" />}
        {showMain && <div className="flex min-h-0 min-w-0 flex-1 flex-col">{main}</div>}
      </div>
    </div>
  )
}

export default { views: { "stage/main": Stage } } satisfies ModuleWeb
