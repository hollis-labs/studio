// The Create view (create/studio): make an image, a sound effect, a voice line or music
// without the agent. The prompt and a few quiet pickers on the left with the estimate beside
// Generate, the result in place beneath, and the recent creations at the side (beneath, at a
// narrow width).
//
// What the suites offer comes from this module's free reads (GET options, models, voices).
// The estimate is the media module's (POST /api/m/media/estimate, the tool's own plan, which
// calls nothing paid), and Generate is POST /api/m/media/run: the media module's spend gate,
// approval card and ledger apply. The page never reaches a suite. Results are shown through
// the assets module (its index, file route, Viewer route), which is synced after each call so
// the new asset shows at once.
//
// The Project picker in the header shows and sets the current project (the projects module's
// routes; hidden when the app has no projects module). Generate passes the project and tags
// shown here explicitly, so what a call is recorded under is what this window says, whatever
// another window or the agent switches meanwhile.
//
// When that project has a media Kit (read with media's GET kit), image mode offers its
// identities and variants and, by default, leaves provider, model, size and quality to the Kit's
// image defaults; voice mode offers its cast. After a run of two or more images under a Kit, the
// person can record which they pick and why (media's POST kit_pick: one design_kit_pick, by the
// signed-in person; no agent can).
import { Icon, type ModuleWeb, useEvent, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Badge, type BadgeTone } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { Input } from "@/components/ui/input"
import { Item, ItemContent, ItemDescription, ItemTitle } from "@/components/ui/item"
import { Label } from "@/components/ui/label"
import { ScrollArea } from "@/components/ui/scroll-area"
import { SectionLabel } from "@/components/ui/section-label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Separator } from "@/components/ui/separator"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { Text } from "@/components/ui/text"
import { Textarea } from "@/components/ui/textarea"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { ViewHeader } from "@/components/ui/view-header"

// ---- what the routes return ---------------------------------------------------------------

interface ImageProvider {
  id: string
  outputs: string[]
  transparency: boolean
  latency?: string
  cost_model: string
  status?: string
}

interface AudioProvider {
  id: string
  cost?: string
  note?: string
  models?: Record<string, number>
}

interface Options {
  image: ImageProvider[]
  image_left_out: (ImageProvider & { reason?: string })[]
  image_error?: string
  voice: AudioProvider[]
  music: AudioProvider[]
  sfx: AudioProvider[]
  audio_left_out: (AudioProvider & { reason?: string })[]
  audio_error?: string
}

interface Model {
  id: string
  estimate_usd: number | null
  observed_cost_usd: number | null
}

interface Voice {
  id: string
  name: string
  detail?: string
}

/** media's POST /estimate. */
interface Quote {
  estimate_usd: number
  basis: string
  spend_today_usd: number
  per_call_limit_usd: number
  daily_limit_usd: number
  would_ask: boolean
  why?: string
  missing?: string[]
  kit?: string
  line: string
}

/** media's POST /run (media.Result), as far as this page reads it. */
interface MediaResult {
  status: "done" | "running" | "denied"
  call_id: string
  /** The media Kit the call was pinned to (slug@n). */
  kit?: string
  message?: string
  asset_ids?: string[]
  cost: string
  job_id?: string
}

/** A media ledger row (GET /api/m/media/spend recent). */
interface Call {
  id: string
  created_at: string
  suite: string
  tool: string
  provider: string
  summary: string
  estimate_usd: number
  actual_usd: number | null
  status: string
  asset_ids: string[] | null
  cost_is_estimate: boolean
  error?: string
  project?: string
  tags?: string[]
}

/** The projects module's GET /list, as far as this page reads it. */
interface ProjectList {
  current: string
  projects: { slug: string; name: string; tags: string[]; kit?: string }[]
}

/** media's GET /kit: a Kit's current version and the ids a call can name (never its text). */
interface KitInfo {
  ref: string
  slug: string
  version: number
  title: string
  identities: { id: string; kind?: string; title?: string }[]
  variants: string[]
  default_variant?: string
  voice_cast: { id: string; provider: string; voice: string; model?: string }[]
  image_defaults?: Record<string, string | number>
}

/** The assets module's GET /asset/{suite}/{id}, as far as this page reads it. */
interface Asset {
  suite: string
  id: string
  kind: string
  format: string
  width?: number
  height?: number
  duration_s?: number
  provider: string
  model: string
  prompt: string
  cost_usd: number | null
  file_url: string
  file_available: boolean
  missing: boolean
}

// ---- the four modes and their inputs --------------------------------------------------------

type Mode = "image" | "sfx" | "voice" | "music"

const MODES: { id: Mode; label: string; icon: string; tool: string; suite: string; noun: string }[] = [
  { id: "image", label: "Image", icon: "image", tool: "media_image_generate", suite: "design", noun: "image" },
  { id: "sfx", label: "Sound effect", icon: "audio-waveform", tool: "media_sfx", suite: "audio", noun: "sound effect" },
  { id: "voice", label: "Voice", icon: "mic", tool: "media_voice", suite: "audio", noun: "voice line" },
  { id: "music", label: "Music", icon: "eighth-notes", tool: "media_music", suite: "audio", noun: "piece of music" },
]
const modeOf = (m: Mode) => MODES.find((x) => x.id === m) ?? MODES[0]

interface ImageForm {
  prompt: string
  provider: string
  model: string
  size: string
  n: number
  transparent: boolean
  quality: string
  output: string
  /** With a Kit: the identity and style variant ("" for none / the Kit's default). */
  identity: string
  variant: string
  /** With a Kit: leave provider, model, size and quality to its image defaults. */
  kitDefaults: boolean
}
interface SfxForm {
  prompt: string
  duration_s: string
  loop: boolean
}
interface VoiceForm {
  text: string
  provider: string
  voice: string
  /** With a Kit: the voice_cast id ("" for none); its voice replaces provider and voice. */
  character: string
}
interface MusicForm {
  prompt: string
  provider: string
  model: string
  seconds: string
  vocals: boolean
}
interface Forms {
  image: ImageForm
  sfx: SfxForm
  voice: VoiceForm
  music: MusicForm
}

const START: Forms = {
  image: { prompt: "", provider: "", model: "", size: "", n: 1, transparent: false, quality: "medium", output: "vector", identity: "", variant: "", kitDefaults: true },
  sfx: { prompt: "", duration_s: "2", loop: false },
  voice: { text: "", provider: "kokoro", voice: "", character: "" },
  music: { prompt: "", provider: "lyria", model: "lyria-3-clip-preview", seconds: "30", vocals: false },
}

/**
 * What each image provider takes, from the design suite's code (shared-services at 4d344fe,
 * design-suite/src/design_suite/providers): sizes it honours, the style or model it reads
 * from `model`, quality and output where they apply.
 */
interface ImageShape {
  sizes?: string[]
  size?: string
  styles?: { value: string; label: string }[]
  quality?: boolean
  output?: boolean
  modelsFromSuite?: boolean
  note?: string
}
const ASPECTS = ["1024x1024", "1024x1536", "1536x1024"]
const IMAGE: Record<string, ImageShape> = {
  "retro-diffusion": {
    sizes: ["64x64", "128x128", "256x256"],
    size: "128x128",
    styles: [
      { value: "rd_fast__default", label: "rd_fast · $0.03" },
      { value: "rd_plus__default", label: "rd_plus · $0.06" },
      { value: "rd_pro__default", label: "rd_pro · $0.18" },
    ],
    note: "Pixel art. Its style is the model; sizes up to 256.",
  },
  pixellab: { sizes: ["32x32", "64x64", "128x128", "256x256"], size: "64x64", note: "Pixel art on small canvases." },
  "codex-imagegen": { sizes: ASPECTS, size: "1024x1024", note: "Uses the ChatGPT subscription. The size is a hint; it returns about 1254 px." },
  "openai-api": { sizes: ASPECTS, size: "1024x1024", quality: true, note: "Clean icons and illustrations; transparent works." },
  "google-api": {
    sizes: ASPECTS,
    size: "1024x1024",
    styles: [
      { value: "gemini-2.5-flash-image", label: "gemini-2.5-flash-image · $0.039" },
      { value: "gemini-3-pro-image-preview", label: "gemini-3-pro-image-preview · $0.134" },
    ],
    note: "The size is a hint in the prompt.",
  },
  openrouter: { sizes: ASPECTS, size: "1024x1024", modelsFromSuite: true, note: "Any image model; the size sets the aspect." },
  recraft: { sizes: ["1024x1024", "1536x1024", "1024x1536"], size: "1024x1024", output: true, note: "Vector output is real SVG." },
}

const VOICE_FALLBACK = ["kokoro", "elevenlabs", "gemini", "openai"]

const num = (s: string, lo: number, hi: number, d: number) => {
  const v = Number.parseFloat(s)
  if (Number.isNaN(v)) return d
  return Math.min(hi, Math.max(lo, v))
}

/** The media tool and input for a mode's form. With a Kit (the project's), the ids named go too. */
function requestOf(mode: Mode, f: Forms, kit: KitInfo | null): { tool: string; input: Record<string, unknown> } {
  const tool = modeOf(mode).tool
  switch (mode) {
    case "image": {
      const s = f.image
      const input: Record<string, unknown> = { prompt: s.prompt.trim(), n: s.n }
      if (kit) {
        if (s.identity) input.identity = s.identity
        if (s.variant) input.variant = s.variant
      }
      if (s.transparent) input.transparent = true
      // The Kit's image defaults fill what is left out, in the estimate and the run alike.
      if (kit && s.kitDefaults) return { tool, input }
      const shape = IMAGE[s.provider] ?? {}
      input.provider = s.provider
      if (s.model) input.model = s.model
      if (s.size) input.size = s.size
      if (shape.quality) input.quality = s.quality
      if (shape.output) input.output = s.output
      return { tool, input }
    }
    case "sfx":
      return { tool, input: { prompt: f.sfx.prompt.trim(), duration_s: num(f.sfx.duration_s, 0.5, 30, 2), loop: f.sfx.loop } }
    case "voice": {
      if (kit && f.voice.character) return { tool, input: { text: f.voice.text.trim(), character: f.voice.character } }
      const input: Record<string, unknown> = { text: f.voice.text.trim(), provider: f.voice.provider }
      if (f.voice.voice) input.voice = f.voice.voice
      return { tool, input }
    }
    case "music": {
      const s = f.music
      const input: Record<string, unknown> = { prompt: s.prompt.trim(), provider: s.provider, vocals: s.vocals }
      // Lyria makes clips of its own length: the suite does not pass seconds to it.
      if (s.provider === "elevenlabs") input.seconds = num(s.seconds, 3, 600, 30)
      if (s.provider === "lyria" && s.model) input.model = s.model
      return { tool, input }
    }
  }
}

// ---- helpers ----------------------------------------------------------------------------------

const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

/** A call to another module's route (media's, assets'): the sdk's api is scoped to this module's own. */
async function call<T>(method: "GET" | "POST", path: string, body?: unknown): Promise<T> {
  const res = await fetch(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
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

const enc = encodeURIComponent

function money(v: number): string {
  if (v > 0 && v < 0.01) return `$${v.toFixed(4)}`
  return `$${v.toFixed(2)}`
}

function when(iso: string): string {
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  const today = new Date()
  return d.toDateString() === today.toDateString()
    ? d.toLocaleTimeString(undefined, { hour: "2-digit", minute: "2-digit" })
    : d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })
}

const isImage = (a: Asset) => a.suite === "design" && (a.kind === "raster" || a.format === "svg")
const isAudio = (a: Asset) => a.suite === "audio" || /^(mp3|wav|ogg|m4a|flac|opus)$/.test(a.format)
const pixelated = (a: Asset) => (a.width ?? 999) <= 128 && (a.height ?? 999) <= 128

const STATUS: Record<string, { label: string; tone: BadgeTone }> = {
  approved_auto: { label: "running", tone: "info" },
  approved_by_owner: { label: "running", tone: "info" },
  done: { label: "done", tone: "success" },
  denied: { label: "denied", tone: "warning" },
  failed: { label: "failed", tone: "destructive" },
  unknown: { label: "unknown", tone: "attention" },
}

const TOOL_LABEL: Record<string, string> = {
  design_generate: "Image",
  design_edit: "Image edit",
  design_vectorize: "Vectorize",
  audio_tts: "Voice",
  audio_sfx: "Sound effect",
  audio_music: "Music",
}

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

/** An asset from the assets index; when it is not there yet, sync the index once and look again. */
async function loadAsset(suite: string, id: string): Promise<Asset> {
  // fetch=1: an asset the library has not indexed yet (just made) is read from its suite now,
  // without waiting for a full sync.
  return call<Asset>("GET", `/api/m/assets/asset/${enc(suite)}/${enc(id)}?fetch=1`)
}

// ---- small parts ----------------------------------------------------------------------------

/** A quiet labelled picker. */
function Picker({
  label,
  value,
  onChange,
  items,
  wide,
  disabled,
}: {
  label: string
  value: string
  onChange: (v: string) => void
  items: { value: string; label: string; detail?: string }[]
  wide?: boolean
  disabled?: boolean
}) {
  return (
    <span className="flex max-w-full min-w-0 shrink-0 items-center gap-1.5">
      <Text variant="label" tone="muted">
        {label}
      </Text>
      <Select value={value} onValueChange={(v) => onChange(String(v ?? ""))} items={items} disabled={disabled}>
        <SelectTrigger size="sm" aria-label={label} className={wide ? "max-w-[min(20rem,calc(100vw-7rem))] min-w-28" : "max-w-44 min-w-20"}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent className={items.some((i) => i.detail) ? "min-w-[min(28rem,calc(100vw-2rem))]" : undefined}>
          {items.map((o) => (
            <SelectItem key={o.value} value={o.value}>
              <span className="flex min-w-0 flex-col">
                <span>{o.label}</span>
                {o.detail && (
                  <Text variant="meta" tone="muted" className="truncate">
                    {o.detail}
                  </Text>
                )}
              </span>
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </span>
  )
}

function Toggle({ label, checked, onChange }: { label: string; checked: boolean; onChange: (v: boolean) => void }) {
  return (
    <Label className="gap-1.5">
      <Switch size="sm" checked={checked} onCheckedChange={(c) => onChange(Boolean(c))} />
      <Text variant="label" tone="muted">
        {label}
      </Text>
    </Label>
  )
}

function NumberField({
  label,
  value,
  onChange,
  min,
  max,
  step,
  unit,
}: {
  label: string
  value: string
  onChange: (v: string) => void
  min: number
  max: number
  step: number
  unit: string
}) {
  return (
    <span className="flex items-center gap-1.5">
      <Text variant="label" tone="muted">
        {label}
      </Text>
      <Input
        controlSize="xs"
        type="number"
        inputMode="decimal"
        min={min}
        max={max}
        step={step}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-label={`${label} (${min} to ${max} ${unit})`}
        className="w-20"
      />
      <Text variant="label" tone="muted">
        {unit}
      </Text>
    </span>
  )
}

/** One made thing, shown as itself, with what can be done with it. */
function Made({
  a,
  big,
  onViewer,
  onAssets,
  note,
  pick,
}: {
  a: Asset
  big: boolean
  onViewer: () => void
  onAssets: () => void
  note?: string
  /** Offered after a run under a Kit: whether this one is picked. */
  pick?: { checked: boolean; onChange: (v: boolean) => void }
}) {
  let body: ReactNode
  if (!a.file_available) {
    body = (
      <Text tone="muted">{a.missing ? "The suite no longer lists this asset." : "Its file is not on this host, or not inside the suite's home."}</Text>
    )
  } else if (isImage(a)) {
    body = (
      <div className={`flex w-full items-center justify-center overflow-hidden ${big ? "h-[min(55vh,30rem)]" : "h-56"}`}>
        <img
          src={a.file_url}
          alt={a.prompt || a.id}
          className={`max-h-full max-w-full object-contain ${pixelated(a) ? "[image-rendering:pixelated] size-full" : ""}`}
        />
      </div>
    )
  } else if (isAudio(a)) {
    body = (
      <div className="flex w-full flex-col gap-2 py-4">
        <Icon name="audio-lines" className="size-10 self-center" aria-hidden="true" />
        {/* biome-ignore lint/a11y/useMediaCaption: generated sound effects, voice and music have no captions */}
        <audio controls preload="metadata" src={a.file_url} className="w-full" aria-label={`Play ${a.id}`} />
      </div>
    )
  } else {
    body = <Icon name="file" className="size-10" aria-hidden="true" />
  }
  const facts = [
    a.provider && [a.provider, a.model].filter(Boolean).join(" / "),
    a.width && a.height ? `${a.width}×${a.height}` : "",
    a.duration_s ? `${a.duration_s.toFixed(1)} s` : "",
    a.format,
  ].filter(Boolean)
  return (
    <figure className="flex min-w-0 flex-col gap-2">
      <figcaption className="flex min-w-0 flex-wrap items-center gap-2">
        <Text variant="meta" tone="muted" className="min-w-0 flex-1 truncate">
          {a.id} · {facts.join(" · ")}
        </Text>
        {pick && <Toggle label="Pick" checked={pick.checked} onChange={pick.onChange} />}
        <Button size="xs" variant="outline" onClick={onViewer} disabled={!a.file_available}>
          <Icon name="scan-search" />
          Open in Viewer
        </Button>
        <Button size="xs" variant="outline" onClick={onAssets}>
          <Icon name="images" />
          Show in Assets
        </Button>
      </figcaption>
      {body}
      {note && (
        <Text variant="meta" tone="muted" role="status">
          {note}
        </Text>
      )}
    </figure>
  )
}

/**
 * The person's pick among the images one run made under a Kit: which, and why (required).
 * POST /api/m/media/kit_pick records it with one design_kit_pick, by the signed-in person.
 * Providers were shown with each image, so the pick is not blind.
 */
function PickPanel({
  callId,
  kit,
  shown,
  picked,
  context,
}: {
  callId: string
  kit: string
  shown: string[]
  picked: string[]
  context: { identity?: string; variant?: string }
}) {
  const [reason, setReason] = useState("")
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState("")
  const [done, setDone] = useState(false)
  useEffect(() => {
    setReason("")
    setNote("")
    setDone(false)
  }, [callId])
  const record = async () => {
    setBusy(true)
    setNote("")
    try {
      await call("POST", "/api/m/media/kit_pick", { call_id: callId, shown, picked, reason: reason.trim(), blind: false, ...context })
      setDone(true)
      setNote(`Recorded in ${kit}'s taste log.`)
    } catch (e) {
      setNote(message(e))
    }
    setBusy(false)
  }
  return (
    <section className="flex flex-col gap-1.5" aria-label="Your pick">
      <SectionLabel>Your pick</SectionLabel>
      <Text variant="meta" tone="muted">
        {picked.length === 0
          ? `Switch on Pick for the one you would keep, then say why. It goes to ${kit}'s taste log.`
          : `Picked ${picked.length} of ${shown.length} for ${kit}. Say why.`}
      </Text>
      <Textarea rows={2} value={reason} onChange={(e) => setReason(e.target.value)} placeholder="Why this one" aria-label="Why you picked it" disabled={done} />
      <div className="flex flex-wrap items-center gap-2">
        <Button size="sm" variant="outline" onClick={() => void record()} disabled={busy || done || picked.length === 0 || !reason.trim()}>
          {busy ? <Spinner /> : <Icon name="check" />}
          Record pick
        </Button>
        {note && (
          <Text variant="meta" tone="muted" role="status">
            {note}
          </Text>
        )}
      </div>
    </section>
  )
}

// ---- the view -------------------------------------------------------------------------------

/** What the stage shows: a run in progress or finished, or assets opened from the list. */
interface Stage {
  busy?: boolean
  started?: number
  request?: { tool: string; input: Record<string, unknown> }
  result?: MediaResult
  error?: string
  assets?: Asset[]
  loadError?: string
  from?: "run" | "recent" | "args"
  label?: string
  /** The mode a run was made in: its result is shown in that mode only. */
  mode?: Mode
  /** Made: the new asset is being brought into the library to show it. */
  adding?: boolean
}

function Studio({ win, desk, api }: ViewProps) {
  const initialMode = MODES.some((m) => m.id === win.args?.mode) ? (win.args.mode as Mode) : "image"
  const [mode, setMode] = useState<Mode>(initialMode)
  const [forms, setForms] = useState<Forms>(START)
  const [options, setOptions] = useState<Options | null>(null)
  const [optionsError, setOptionsError] = useState("")
  const [models, setModels] = useState<Model[] | null>(null)
  const [modelsError, setModelsError] = useState("")
  const [voices, setVoices] = useState<Record<string, { voices: Voice[]; error?: string }>>({})
  const [quote, setQuote] = useState<{ key: string; q?: Quote; error?: string } | null>(null)
  // Bumped after each generation, so the estimate line re-reads today's spend.
  const [spent, setSpent] = useState(0)
  const [stageAll, setStage] = useState<Stage>({})
  const [recent, setRecent] = useState<Call[] | null>(null)
  const [notes, setNotes] = useState<Record<string, string>>({})
  const [now, setNow] = useState(Date.now())
  // The projects (null: the app has no projects module), the current one ("" none), and the
  // tags this window adds to its calls.
  const [projects, setProjects] = useState<ProjectList | null>(null)
  const [projectNote, setProjectNote] = useState("")
  const [tagsText, setTagsText] = useState("")
  // The current project's media Kit (null: none, or not read; kitNote says why).
  const [kit, setKit] = useState<KitInfo | null>(null)
  const [kitNote, setKitNote] = useState("")
  // The images picked on the stage, for the Kit's taste log.
  const [picked, setPicked] = useState<string[]>([])

  const root = useRef<HTMLDivElement>(null)
  const width = useWidth(root)
  const wide = width === 0 || width >= 820

  const set = <K extends Mode>(m: K, patch: Partial<Forms[K]>) => setForms((f) => ({ ...f, [m]: { ...f[m], ...patch } }))

  // What the suites offer.
  useEffect(() => {
    api.get<Options>("options").then(
      (o) => {
        setOptions(o)
        setOptionsError("")
      },
      (e) => setOptionsError(message(e)),
    )
  }, [api])

  // The image provider: the first available one until the owner picks; its defaults follow.
  const imageProviders = options?.image ?? []
  useEffect(() => {
    if (!options || forms.image.provider) return
    const p = options.image[0]?.id
    if (p) pickProvider(p)
  }, [options])

  const pickProvider = (p: string) => {
    const shape = IMAGE[p] ?? {}
    set("image", {
      provider: p,
      model: shape.styles?.[0]?.value ?? "",
      size: shape.size ?? "",
      transparent: forms.image.transparent && Boolean(imageProviders.find((x) => x.id === p)?.transparency),
    })
  }

  // OpenRouter's models, read when it is chosen.
  useEffect(() => {
    if (forms.image.provider !== "openrouter" || models) return
    api.get<{ models: Model[] }>("models?provider=openrouter").then(
      (r) => {
        setModels(r.models)
        setModelsError("")
        setForms((f) =>
          f.image.provider === "openrouter" && !f.image.model
            ? { ...f, image: { ...f.image, model: r.models.find((m) => m.id === "google/gemini-3.1-flash-image")?.id ?? r.models[0]?.id ?? "" } }
            : f,
        )
      },
      (e) => setModelsError(message(e)),
    )
  }, [api, forms.image.provider, models])

  // The voices of the chosen TTS provider, read once each.
  const vp = forms.voice.provider
  useEffect(() => {
    if (mode !== "voice" || voices[vp]) return
    api.get<{ voices: Voice[] }>(`voices?provider=${enc(vp)}`).then(
      (r) => setVoices((v) => ({ ...v, [vp]: { voices: r.voices } })),
      (e) => setVoices((v) => ({ ...v, [vp]: { voices: [], error: message(e) } })),
    )
  }, [api, mode, vp, voices])

  // The request as it stands, and its estimate ~400 ms after the last change.
  const request = useMemo(() => requestOf(mode, forms, kit), [mode, forms, kit])
  const key = JSON.stringify(request)
  const ready = mode !== "image" || Boolean(forms.image.provider) || (kit !== null && forms.image.kitDefaults)
  useEffect(() => {
    if (!ready) return
    let live = true
    const t = setTimeout(() => {
      call<Quote>("POST", "/api/m/media/estimate", request).then(
        (q) => live && setQuote({ key, q }),
        (e) => live && setQuote({ key, error: message(e) }),
      )
    }, 400)
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [key, ready, request, spent])

  // The projects and the current one.
  const loadProjects = useCallback(() => {
    call<ProjectList>("GET", "/api/m/projects/list?status=active").then(
      (l) => setProjects(l),
      () => setProjects(null),
    )
  }, [])
  useEffect(loadProjects, [loadProjects])
  useEvent("projects.changed", loadProjects)
  const pickProject = (slug: string) => {
    const v = slug === "_none" ? "" : slug
    setProjects((l) => (l ? { ...l, current: v } : l))
    call("POST", "/api/m/projects/current", { slug: v }).then(
      () => setProjectNote(""),
      (e) => {
        setProjectNote(message(e))
        loadProjects()
      },
    )
  }
  const projectName = (slug?: string) => projects?.projects.find((p) => p.slug === slug)?.name ?? slug ?? ""

  // The current project's Kit, read when it changes. A Kit that cannot be read is said; the
  // estimate (and a run) then refuse with the reason, as the media module does.
  const kitSlug = projects?.projects.find((p) => p.slug === projects.current)?.kit ?? ""
  useEffect(() => {
    if (!kitSlug) {
      setKit(null)
      setKitNote("")
      return
    }
    let live = true
    call<KitInfo>("GET", `/api/m/media/kit?slug=${enc(kitSlug)}`).then(
      (k) => {
        if (!live) return
        setKit(k)
        setKitNote("")
        setForms((f) => ({
          ...f,
          image: {
            ...f.image,
            identity: k.identities.some((i) => i.id === f.image.identity) ? f.image.identity : "",
            variant: k.variants.includes(f.image.variant) ? f.image.variant : "",
          },
          voice: { ...f.voice, character: k.voice_cast.some((v) => v.id === f.voice.character) ? f.voice.character : "" },
        }))
      },
      (e) => {
        if (!live) return
        setKit(null)
        setKitNote(`The Kit ${kitSlug} could not be read: ${message(e)}`)
      },
    )
    return () => {
      live = false
    }
  }, [kitSlug])
  const tagList = tagsText
    .split(",")
    .map((t) => t.trim())
    .filter(Boolean)

  // The recent creations: media's ledger.
  const loadRecent = useCallback(() => {
    call<{ recent: Call[] }>("GET", "/api/m/media/spend").then(
      (s) => setRecent(s.recent ?? []),
      () => setRecent((r) => r ?? []),
    )
  }, [])
  useEffect(loadRecent, [loadRecent])
  useEvent("media.changed", loadRecent)

  // Opened on an asset (args.asset = "<suite>/<id>"): show it.
  const argAsset = typeof win.args?.asset === "string" ? (win.args.asset as string) : ""
  useEffect(() => {
    const [s, i] = argAsset.split("/")
    if (!s || !i) return
    setStage({ from: "args", label: "Opened" })
    loadAsset(s, i).then(
      (a) => setStage({ from: "args", label: "Opened", assets: [a] }),
      (e) => setStage({ from: "args", label: "Opened", loadError: message(e) }),
    )
  }, [argAsset])

  // The elapsed time while a call runs.
  useEffect(() => {
    if (!stageAll.busy) return
    const t = setInterval(() => setNow(Date.now()), 1000)
    return () => clearInterval(t)
  }, [stageAll.busy])

  const shown = (stageAll.assets ?? []).map((a) => `${a.suite}/${a.id}`)
  useEffect(
    () => desk.report(win.id, { kind: "data", ref: `create:${mode}`, selection: shown.length ? shown.join(" ") : undefined }),
    [desk, win.id, mode, shown.join(" ")],
  )

  const generate = async (asked = request) => {
    if (stageAll.busy) return
    // What the call is recorded under: this window's project and tags, passed explicitly. A
    // repeat ("Again") keeps the ones it was made with.
    const req =
      asked === request && projects
        ? { ...asked, input: { ...asked.input, project: projects.current, ...(tagList.length ? { tags: tagList } : {}) } }
        : asked
    const made = MODES.find((m) => m.tool === req.tool) ?? MODES[0]
    const suite = made.suite
    const base: Stage = { request: req, from: "run", mode: made.id }
    setPicked([])
    setStage({ ...base, busy: true, started: Date.now() })
    setNow(Date.now())
    try {
      const res = await call<MediaResult>("POST", "/api/m/media/run", req)
      const made = res.status === "done" && (res.asset_ids?.length ?? 0) > 0
      setStage({ ...base, result: res, adding: made })
      if (made && res.asset_ids) {
        const assets = await Promise.all(res.asset_ids.map((id) => loadAsset(suite, id).catch(() => null)))
        const found = assets.filter((a): a is Asset => a !== null)
        setStage({
          ...base,
          result: res,
          assets: found,
          loadError: found.length < res.asset_ids.length ? `Not in the library yet: ${res.asset_ids.join(", ")}.` : undefined,
        })
      }
    } catch (e) {
      setStage({ ...base, error: message(e) })
    }
    setSpent((n) => n + 1)
    loadRecent()
  }

  const openRecent = (c: Call) => {
    const ids = c.asset_ids ?? []
    if (ids.length === 0) return
    const label = `${TOOL_LABEL[c.tool] ?? c.tool}, ${when(c.created_at)}`
    setStage({ from: "recent", label })
    Promise.all(ids.map((id) => loadAsset(c.suite, id).catch(() => null))).then((as) => {
      const found = as.filter((a): a is Asset => a !== null)
      setStage({ from: "recent", label, assets: found, loadError: found.length ? undefined : "Not in the library: the suite may no longer list it." })
    })
  }

  const viewer = (a: Asset) => {
    call("POST", `/api/m/assets/open/${enc(a.suite)}/${enc(a.id)}`).then(
      () => setNotes((n) => ({ ...n, [a.id]: "Opened in the Viewer." })),
      (e) => setNotes((n) => ({ ...n, [a.id]: message(e) })),
    )
  }
  const showInAssets = (a: Asset) => {
    void desk.open("assets", { args: { selected: `${a.suite}/${a.id}` } })
  }

  const m = modeOf(mode)
  const promptValue = mode === "voice" ? forms.voice.text : forms[mode].prompt
  const setPrompt = (v: string) => (mode === "voice" ? set("voice", { text: v }) : set(mode, { prompt: v } as Partial<Forms[typeof mode]>))
  const canGenerate = !stageAll.busy && ready && promptValue.trim() !== ""
  const q = quote?.key === key ? quote : null

  // ---- the inputs of each mode ----
  let pickers: ReactNode = null
  let about = ""
  if (mode === "image") {
    const s = forms.image
    const shape = IMAGE[s.provider] ?? {}
    // With the Kit's defaults on, the Kit names the provider (the estimate says which).
    const kitOn = kit !== null && s.kitDefaults
    const defaults = kit?.image_defaults ?? {}
    const prov = imageProviders.find((p) => p.id === (kitOn ? String(defaults.provider ?? "") : s.provider))
    about = kitOn
      ? `The Kit's image defaults: ${
          ["provider", "model", "size", "quality"]
            .filter((k) => defaults[k] !== undefined && defaults[k] !== "")
            .map((k) => String(defaults[k]))
            .join(" · ") || "none, so Studio's"
        }.`
      : [shape.note, prov?.cost_model].filter(Boolean).join(" Cost: ")
    const kitPickers = kit && (
      <>
        <Badge size="xs" variant="outline" title={kit.title}>
          Kit {kit.ref}
        </Badge>
        {kit.identities.length > 0 && (
          <Picker
            label="Identity"
            value={s.identity || "_none"}
            onChange={(v) => set("image", { identity: v === "_none" ? "" : v })}
            items={[
              { value: "_none", label: "None" },
              ...kit.identities.map((i) => ({ value: i.id, label: i.id, detail: [i.kind, i.title].filter(Boolean).join(" · ") || undefined })),
            ]}
          />
        )}
        {kit.variants.length > 0 && (
          <Picker
            label="Variant"
            value={s.variant || "_default"}
            onChange={(v) => set("image", { variant: v === "_default" ? "" : v })}
            items={[
              { value: "_default", label: kit.default_variant ? `Default (${kit.default_variant})` : "Default" },
              ...kit.variants.map((v) => ({ value: v, label: v })),
            ]}
          />
        )}
        <Toggle label="Kit defaults" checked={s.kitDefaults} onChange={(v) => set("image", { kitDefaults: v })} />
      </>
    )
    pickers = (
      <>
        {kitPickers}
        {!kitOn && (
          <>
        <Picker
          label="Provider"
          value={s.provider}
          onChange={pickProvider}
          items={imageProviders.map((p) => ({ value: p.id, label: p.id, detail: p.cost_model }))}
          disabled={imageProviders.length === 0}
        />
        {shape.styles && (
          <Picker label={s.provider === "retro-diffusion" ? "Style" : "Model"} value={s.model} onChange={(v) => set("image", { model: v })} items={shape.styles} wide />
        )}
        {shape.modelsFromSuite && (
          <Picker
            label="Model"
            value={s.model}
            onChange={(v) => set("image", { model: v })}
            items={(models ?? []).map((x) => ({
              value: x.id,
              label: x.id,
              detail: x.estimate_usd !== null ? `~${money(x.estimate_usd)} an image` : undefined,
            }))}
            wide
            disabled={!models}
          />
        )}
        {shape.sizes && <Picker label="Size" value={s.size} onChange={(v) => set("image", { size: v })} items={shape.sizes.map((z) => ({ value: z, label: z }))} />}
        {shape.quality && (
          <Picker
            label="Quality"
            value={s.quality}
            onChange={(v) => set("image", { quality: v })}
            items={["low", "medium", "high"].map((z) => ({ value: z, label: z }))}
          />
        )}
        {shape.output && (
          <Picker label="Output" value={s.output} onChange={(v) => set("image", { output: v })} items={["vector", "raster"].map((z) => ({ value: z, label: z }))} />
        )}
          </>
        )}
        <span className="flex items-center gap-1.5">
          <Text variant="label" tone="muted">
            Images
          </Text>
          <ToggleGroup size="sm" spacing={0} value={[String(s.n)]} onValueChange={(v: string[]) => v[0] && set("image", { n: Number(v[0]) })} aria-label="Images">
            {["1", "2", "3", "4"].map((n) => (
              <ToggleGroupItem key={n} value={n} aria-label={`${n} ${n === "1" ? "image" : "images"}`}>
                {n}
              </ToggleGroupItem>
            ))}
          </ToggleGroup>
        </span>
        {prov?.transparency && <Toggle label="Transparent" checked={s.transparent} onChange={(v) => set("image", { transparent: v })} />}
      </>
    )
    if (!kitOn && s.provider === "openrouter" && modelsError) about = `${about} Models could not be read: ${modelsError}`
  } else if (mode === "sfx") {
    const s = forms.sfx
    about = options?.sfx[0] ? `ElevenLabs sound effects (${options.sfx[0].note ?? "0.5-30 s"}). Be specific: material, size, distance, tail.` : ""
    pickers = (
      <>
        <NumberField label="Length" value={s.duration_s} onChange={(v) => set("sfx", { duration_s: v })} min={0.5} max={30} step={0.5} unit="s" />
        <Toggle label="Loop" checked={s.loop} onChange={(v) => set("sfx", { loop: v })} />
      </>
    )
  } else if (mode === "voice") {
    const s = forms.voice
    const provs = options?.voice.length ? options.voice : VOICE_FALLBACK.map((id) => ({ id }) as AudioProvider)
    const vs = voices[s.provider]
    const cast = kit && s.character ? kit.voice_cast.find((v) => v.id === s.character) : undefined
    about = cast
      ? `The Kit's voice for ${cast.id}: ${[cast.provider, cast.voice, cast.model].filter(Boolean).join(" · ")}.`
      : `${s.provider}: ${provs.find((p) => p.id === s.provider)?.cost ?? "cost unknown"}`
    if (!cast && vs?.error) about = `${about} Voices could not be read: ${vs.error}`
    pickers = (
      <>
        {kit && kit.voice_cast.length > 0 && (
          <>
            <Badge size="xs" variant="outline" title={kit.title}>
              Kit {kit.ref}
            </Badge>
            <Picker
              label="Character"
              value={s.character || "_none"}
              onChange={(v) => set("voice", { character: v === "_none" ? "" : v })}
              items={[{ value: "_none", label: "None" }, ...kit.voice_cast.map((v) => ({ value: v.id, label: v.id, detail: `${v.provider} · ${v.voice}` }))]}
            />
          </>
        )}
        {!cast && (
          <>
            <Picker
              label="Provider"
              value={s.provider}
              onChange={(v) => set("voice", { provider: v, voice: "" })}
              items={provs.map((p) => ({ value: p.id, label: p.id, detail: p.cost }))}
            />
            <Picker
              label="Voice"
              value={s.voice || "_default"}
              onChange={(v) => set("voice", { voice: v === "_default" ? "" : v })}
              items={[{ value: "_default", label: "Default" }, ...(vs?.voices ?? []).map((v) => ({ value: v.id, label: v.name, detail: v.detail }))]}
              wide
              disabled={!vs}
            />
          </>
        )}
      </>
    )
  } else {
    const s = forms.music
    const provs = options?.music.length ? options.music : [{ id: "lyria" }, { id: "elevenlabs" }]
    const lyria = provs.find((p) => p.id === "lyria")
    about =
      s.provider === "lyria"
        ? "Lyria makes clips of about 30 s; their length is its own."
        : (provs.find((p) => p.id === "elevenlabs")?.note ?? "Full tracks at the length you ask.")
    pickers = (
      <>
        <Picker
          label="Provider"
          value={s.provider}
          onChange={(v) => set("music", { provider: v })}
          items={provs.map((p) => ({
            value: p.id,
            label: p.id,
            detail: p.id === "lyria" ? "per clip, about 30 s" : (p.note ?? "per minute of music"),
          }))}
        />
        {s.provider === "lyria" && lyria?.models && (
          <Picker
            label="Model"
            value={s.model}
            onChange={(v) => set("music", { model: v })}
            items={Object.entries(lyria.models).map(([id, usd]) => ({ value: id, label: `${id} · ${money(usd)}` }))}
            wide
          />
        )}
        {s.provider === "elevenlabs" && (
          <NumberField label="Length" value={s.seconds} onChange={(v) => set("music", { seconds: v })} min={3} max={600} step={1} unit="s" />
        )}
        <Toggle label="Vocals" checked={s.vocals} onChange={(v) => set("music", { vocals: v })} />
      </>
    )
  }

  const suiteError = mode === "image" ? options?.image_error : options?.audio_error
  const leftOut = mode === "image" ? (options?.image_left_out ?? []) : []

  const composer = (
    <section className="flex flex-col gap-2 p-3" aria-label={`Make ${m.noun === "image" ? "an image" : `a ${m.noun}`}`}>
      <Textarea
        value={promptValue}
        onChange={(e) => setPrompt(e.target.value)}
        onKeyDown={(e) => {
          if (e.key === "Enter" && (e.metaKey || e.ctrlKey) && canGenerate) {
            e.preventDefault()
            void generate()
          }
        }}
        rows={wide ? 4 : 3}
        placeholder={
          mode === "voice"
            ? "What should be said"
            : mode === "image"
              ? "What to make: subject, style, framing"
              : mode === "sfx"
                ? "The sound: material, size, distance, tail"
                : "Genre, mood, tempo, instruments, arc"
        }
        aria-label={mode === "voice" ? "Text to speak" : "Prompt"}
      />
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">{pickers}</div>
      {about && (
        <Text variant="meta" tone="muted">
          {about}
        </Text>
      )}
      {kitNote && (
        <Text variant="meta" tone="muted" role="status">
          {kitNote}
        </Text>
      )}
      {(optionsError || suiteError) && (
        <Text variant="meta" tone="muted" role="status">
          The {m.suite} suite could not be read: {optionsError || suiteError}
        </Text>
      )}
      {leftOut.length > 0 && (
        <Text variant="meta" tone="muted">
          Not offered (unavailable): {leftOut.map((p) => `${p.id}${p.reason ? ` (${p.reason})` : ""}`).join(", ")}.
        </Text>
      )}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <Button onClick={() => void generate()} disabled={!canGenerate} aria-busy={stageAll.busy || undefined}>
          {stageAll.busy ? <Spinner /> : <Icon name="sparkles" />}
          Generate
        </Button>
        <span className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1" aria-live="polite">
          {!q && ready && <Spinner />}
          {q?.q && (
            <Text title={q.q.basis} className="tabular-nums">
              {q.q.line}
            </Text>
          )}
          {q?.q?.would_ask && (
            <Badge size="xs" tone="attention" dot>
              will ask you first
            </Badge>
          )}
          {q?.error && (
            <Text tone="muted">No estimate: {q.error}</Text>
          )}
        </span>
      </div>
      {q?.q?.would_ask && q.q.why && (
        <Text variant="meta" tone="muted">
          Because {q.q.why}. An approval card asks you before anything is spent.
        </Text>
      )}
      {q?.q && !q.q.would_ask && (
        <Text variant="meta" tone="muted">
          {q.q.basis}. Within your limits ({money(q.q.per_call_limit_usd)} a call, {money(q.q.daily_limit_usd)} a day).
        </Text>
      )}
    </section>
  )

  // ---- the stage ----
  // A finished run belongs to the mode it was made in; another mode starts empty.
  const stage = stageAll.from === "run" && !stageAll.busy && stageAll.mode !== mode ? {} : stageAll
  let stageBody: ReactNode
  if (stage.busy) {
    const secs = Math.max(0, Math.round((now - (stage.started ?? now)) / 1000))
    stageBody = (
      <div className="flex flex-1 flex-col items-center justify-center gap-2 p-6" aria-live="polite">
        <Spinner />
        <Text>Making it… {secs} s</Text>
        <Text variant="meta" tone="muted">
          Through Media's spend limits. If it needs your approval, the card is waiting for you.
        </Text>
      </div>
    )
  } else if (stage.error) {
    stageBody = (
      <div className="flex flex-col gap-2 p-3" role="status">
        <span className="flex items-center gap-2">
          <Badge size="xs" tone="destructive" dot>
            not made
          </Badge>
          <Text className="min-w-0 wrap-break-word">{stage.error}</Text>
        </span>
        <Text variant="meta" tone="muted">
          Media's ledger records it. A refusal counts nothing; a call cut off before the suite answered counts at its estimate, in case it ran.
        </Text>
      </div>
    )
  } else if (stage.result && stage.result.status !== "done") {
    stageBody = (
      <div className="flex flex-col gap-2 p-3" role="status">
        <span className="flex items-center gap-2">
          <Badge size="xs" tone={stage.result.status === "denied" ? "warning" : "info"} dot>
            {stage.result.status === "denied" ? "not run" : "still running"}
          </Badge>
          <Text>{stage.result.cost}</Text>
        </span>
        {stage.result.message && <Text tone="muted">{stage.result.message}</Text>}
      </div>
    )
  } else if (stage.adding || stage.assets || stage.loadError || stage.from === "recent" || stage.from === "args") {
    const assets = stage.assets ?? []
    // Two or more images from one run under a Kit: the person may record a pick.
    const pickable = stage.from === "run" && Boolean(stage.result?.kit) && stage.result?.status === "done" && assets.length >= 2 && assets.every((a) => isImage(a))
    stageBody = (
      <div className="flex flex-col gap-3 p-3">
        {assets.length === 0 && !stage.loadError && (
          <div className="flex h-40 flex-col items-center justify-center gap-2" aria-live="polite">
            <Spinner />
            {stage.adding && <Text variant="meta" tone="muted">Made. Adding it to your library…</Text>}
          </div>
        )}
        <div className={assets.length > 1 && wide ? "grid grid-cols-2 gap-4" : "flex flex-col gap-4"}>
          {assets.map((a) => (
            <Made
              key={a.id}
              a={a}
              big={assets.length === 1}
              onViewer={() => viewer(a)}
              onAssets={() => showInAssets(a)}
              note={notes[a.id]}
              pick={
                pickable
                  ? { checked: picked.includes(a.id), onChange: (v) => setPicked((p) => (v ? [...p.filter((x) => x !== a.id), a.id] : p.filter((x) => x !== a.id))) }
                  : undefined
              }
            />
          ))}
        </div>
        {pickable && stage.result?.kit && (
          <PickPanel
            callId={stage.result.call_id}
            kit={stage.result.kit}
            shown={assets.map((a) => a.id)}
            picked={assets.map((a) => a.id).filter((id) => picked.includes(id))}
            context={{
              identity: typeof stage.request?.input.identity === "string" ? stage.request.input.identity : undefined,
              variant: typeof stage.request?.input.variant === "string" ? stage.request.input.variant : undefined,
            }}
          />
        )}
        {stage.loadError && (
          <Text variant="meta" tone="muted">
            {stage.loadError}
          </Text>
        )}
      </div>
    )
  } else {
    stageBody = (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>Your {m.noun} appears here</EmptyTitle>
          <EmptyDescription>
            Describe it above and press Generate. The estimate shows before you do; anything over your limits asks you first.
          </EmptyDescription>
        </EmptyHeader>
      </Empty>
    )
  }

  const stageHead =
    stage.result || stage.label ? (
      <div className="flex min-w-0 flex-wrap items-center gap-2 px-3 pt-2">
        <SectionLabel>{stage.result ? "Result" : stage.label}</SectionLabel>
        {stage.result?.status === "done" && <Text className="tabular-nums">{stage.result.cost}</Text>}
        {stage.request && !stage.busy && (
          <Button size="xs" variant="outline" className="ml-auto" onClick={() => stage.request && void generate(stage.request)}>
            <Icon name="refresh-cw" />
            Again
          </Button>
        )}
      </div>
    ) : null

  const recentList = (
    <section className="flex flex-col gap-1 p-3" aria-label="Recent creations">
      <SectionLabel>Recent creations</SectionLabel>
      {recent === null ? (
        <Spinner />
      ) : recent.length === 0 ? (
        <Text variant="meta" tone="muted">
          Nothing made yet. What you make here and what the agent makes both show here, with what it cost.
        </Text>
      ) : (
        recent.slice(0, 30).map((c) => {
          const st = STATUS[c.status] ?? { label: c.status, tone: "neutral" as BadgeTone }
          // Denied and failed calls cost nothing; the rest count at the reported cost, else the estimate.
          const free = c.status === "denied" || c.status === "failed"
          const cost = free ? 0 : (c.actual_usd ?? c.estimate_usd)
          const approx = !free && (c.actual_usd === null || c.cost_is_estimate)
          const has = (c.asset_ids ?? []).length > 0
          return (
            <Item key={c.id} as="button" size="dense" disabled={!has} onClick={() => openRecent(c)} title={c.error || c.summary}>
              <ItemContent className="min-w-0">
                <ItemTitle className="w-full min-w-0">
                  <span className="min-w-0 flex-1 truncate">{TOOL_LABEL[c.tool] ?? c.tool}</span>
                  <span className="tabular-nums">
                    {approx ? "~" : ""}
                    {money(cost)}
                  </span>
                </ItemTitle>
                <ItemDescription className="flex min-w-0 items-center gap-1.5">
                  <Badge size="xs" tone={st.tone} dot>
                    {st.label}
                  </Badge>
                  {c.project && (
                    <Badge size="xs" variant="outline" title={`Project ${projectName(c.project)}${c.tags?.length ? `; tags ${c.tags.join(", ")}` : ""}`}>
                      {projectName(c.project)}
                    </Badge>
                  )}
                  <span className="min-w-0 flex-1 truncate">{c.summary}</span>
                  <span className="shrink-0">{when(c.created_at)}</span>
                </ItemDescription>
              </ItemContent>
            </Item>
          )
        })
      )}
    </section>
  )

  return (
    <div ref={root} className="flex h-full min-h-0 flex-col">
      <ViewHeader title="Create" description={wide ? "Make an image, a sound, a voice line or music, within your Media spend limits." : undefined}>
        <ToggleGroup size="sm" spacing={0} value={[mode]} onValueChange={(v: string[]) => v[0] && setMode(v[0] as Mode)} aria-label="What to make">
          {MODES.map((x) => (
            <ToggleGroupItem key={x.id} value={x.id} aria-label={x.label}>
              <Icon name={x.icon} />
              {wide || x.id === mode ? x.label : null}
            </ToggleGroupItem>
          ))}
        </ToggleGroup>
        {projects && (
          <>
            <Picker
              label="Project"
              value={projects.current || "_none"}
              onChange={pickProject}
              items={[
                { value: "_none", label: "None" },
                ...projects.projects.map((p) => ({ value: p.slug, label: p.name, detail: p.tags.length ? p.tags.join(", ") : undefined })),
              ]}
              wide
            />
            <Input
              controlSize="xs"
              value={tagsText}
              onChange={(e) => setTagsText(e.target.value)}
              placeholder="Tags: sandbox, homebrew"
              aria-label="Tags for what you make here, comma separated"
              className="w-40"
            />
          </>
        )}
        {projectNote && (
          <Text variant="meta" tone="muted" role="status">
            {projectNote}
          </Text>
        )}
      </ViewHeader>
      {wide ? (
        <div className="flex min-h-0 flex-1">
          <ScrollArea className="min-h-0 min-w-0 flex-1">
            <div className="flex min-h-full flex-col">
              {composer}
              <Separator />
              {stageHead}
              {stageBody}
            </div>
          </ScrollArea>
          <Separator orientation="vertical" />
          <ScrollArea className="min-h-0 w-80 shrink-0">{recentList}</ScrollArea>
        </div>
      ) : (
        <ScrollArea className="min-h-0 flex-1">
          {composer}
          <Separator />
          {stageHead}
          {stageBody}
          <Separator />
          {recentList}
        </ScrollArea>
      )}
    </div>
  )
}

export default { views: { "create/studio": Studio } } satisfies ModuleWeb
