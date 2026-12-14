import { useEffect, useLayoutEffect, useState, useRef } from "react"
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  ArrowUpRight,
  BookOpen,
  Check,
  CheckCircle2,
  Columns2,
  Download,
  FolderOpen,
  Footprints,
  LockKeyhole,
  LockKeyholeOpen,
  Map,
  MapPin,
  Minus,
  PanelLeft,
  PanelRight,
  Pin,
  Plus,
  Play,
  Redo2,
  Scan,
  Shuffle,
  Undo2,
  Waves,
  X,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import { IconButton } from "@/components/ui/icon-button"
import { Input } from "@/components/ui/input"
import { SectionLabel } from "@/components/ui/section-label"
import { Textarea } from "@/components/ui/textarea"
import { ViewHeader } from "@/components/ui/view-header"
import {
  Dialog,
  DialogContent,
  DialogBody,
  DialogHeader,
  DialogDescription,
  DialogTitle,
  DialogFooter,
} from "@/components/ui/dialog"
import { DistrictMap, landmarks, routeLength, signs } from "./DistrictMap"
import { DistrictReview } from "./DistrictReview"
import {
  generate,
  freshDistrictSeed,
  edit,
  lockBlock,
  reviseCoast,
  keepQuay,
  useNames,
  uses,
  variantNames,
  lotName,
  type District,
  type Variant,
} from "./districtModel"
import { home, type Pack } from "./plan"
import { Place, roomLabel, type Binding } from "./Place"
import { Walkthrough } from "./Walkthrough"

type Note = { id: string; text: string }
type Draft = { binding?: Binding; district: District; note?: Note; pick?: string }
type Page = { drafts: Draft[]; index: number; id: string }
type Overlay = "generate" | "pin" | "inspect" | "places" | "note" | "review" | "open"
const initial = (seed: number): Page => ({
  drafts: ([0, 1, 2] as Variant[]).map((v) => ({ district: generate(seed, v) })),
  index: 0,
  id: "diner",
})
const letters = ["A", "B", "C", "Copy"]
const pitch = [
  "The diner sits across the avenue from the ferry. The bridge keeps an escape route open.",
  "Market lanes draw a crowd. Use the southern service road for a quiet arrival.",
  "Long sight lines across the dock loop. Leave time for a chase to the north.",
]
const quick = (d: District) => variantNames[d.variant]
type DistrictStart = { variant: number; asset?: District; clone?: boolean; nonce: number }

function startPage({ variant, asset, clone }: DistrictStart): Page {
  const page = initial(asset?.seed ?? 84)
  page.index = asset?.variant ?? (variant === 1 || variant === 2 ? variant : 0)
  if (asset) {
    // Preserve the validated history and keep the imported revision available
    // alongside the working copy. Changes to either slot are independent.
    page.drafts[asset.variant] = { district: asset }
    if (clone) {
      page.drafts.push({ district: structuredClone(asset) })
      page.index = 3
    }
  }
  return page
}

type Props = {
  start?: DistrictStart
  onNew?: () => void
  room: Pack
  width: number
  validateRoom: (data: unknown) => Promise<Pack>
  onActivate: (room: Pack) => void
  onEnter: () => void
  onDirty: (v: boolean) => void
  onReport: (d: District | Pack, id: string, ready?: boolean) => void
}

export function DistrictEditor({
  width,
  room,
  validateRoom,
  onActivate,
  onEnter,
  onDirty,
  onReport,
  start,
  onNew,
}: Props) {
  const started = useRef<number | undefined>(undefined)
  const [placeOpen, setPlaceOpen] = useState(false)
  const [placeDirty, setPlaceDirty] = useState(false)
  const [opened, setOpened] = useState(0)
  const placeTrigger = useRef<HTMLButtonElement>(null)
  const [tour, setTour] = useState(false)
  const startTour = useRef<HTMLButtonElement>(null)
  const [page, setPage] = useState(() => initial(84))
  const [past, setPast] = useState<Page[]>([]),
    [future, setFuture] = useState<Page[]>([])
  const [compare, setCompare] = useState<number>()
  const [proposed, setProposed] = useState<District>()
  const [palette, setPalette] = useState(true),
    [inspector, setInspector] = useState(true)
  const [overlay, setOverlay] = useState<Overlay>()
  const [access, setAccess] = useState(true),
    [camera, setCamera] = useState(home)
  const [seed, setSeed] = useState("84")
  const [note, setNote] = useState("")
  const [error, setError] = useState("")
  const [feedback, setFeedback] = useState("")
  const seedField = useRef<HTMLInputElement>(null)
  const noteField = useRef<HTMLTextAreaElement>(null)
  const { index, id, drafts } = page
  const draft = drafts[index],
    current = draft.district
  const linkedRoom = draft.binding?.room ?? room
  const different = linkedRoom.proposal.id !== room.proposal.id
  const d = proposed ?? current
  const block = d.blocks.find((b) => b.id === id) ?? d.blocks[0]
  const locked = d.locks.includes(block.id)
  const pending = !!proposed
  const narrow = width < 945,
    phone = width < 640
  const best = drafts.slice(0, 3).reduce((a, b) => (routeLength(a.district) <= routeLength(b.district) ? a : b))
  const validSeed = /^\d{1,10}$/.test(seed) && Number(seed) <= 4294967295
  // A hidden, mounted editor may receive new props when the room changes.
  // Only an explicit start request can replace its active district.
  useLayoutEffect(() => {
    if (!start || started.current === start.nonce) return
    const preserve = started.current !== undefined || past.length > 0 || future.length > 0
    started.current = start.nonce
    const next = startPage(start)
    const action = start.asset ? (start.clone ? "Cloned" : "Opened") : "Created"
    const message = action + " " + quick(next.drafts[next.index].district)
    if (preserve) commit(next, message)
    else {
      setPage(next)
      setFeedback(message)
      setOverlay(undefined)
      setError("")
      setProposed(undefined)
    }
    setCompare(undefined)
    setCamera(home)
    setTour(false)
    setPlaceOpen(false)
    setPlaceDirty(false)
    setAccess(true)
  }, [start])

  useEffect(() => {
    onDirty(past.length > 0 || pending || placeDirty)
  }, [onDirty, past.length, pending, placeDirty])
  useLayoutEffect(() => {
    onReport(
      current,
      placeOpen ? "diner" : block.id,
      !placeOpen && !tour && !pending && !overlay && compare === undefined,
    )
  }, [current, block.id, onReport, tour, placeOpen, pending, overlay, compare])
  function clear() {
    setError("")
    setFeedback("")
  }
  function open(mode: Overlay) {
    clear()
    if (mode === "generate") setSeed(String(freshDistrictSeed(d.seed)))
    if (mode === "pin") setNote(draft.pick ?? "")
    if (mode === "note") setNote(draft.note?.id === id ? draft.note.text : "")
    setOverlay(mode)
  }
  function commit(next: Page, status: string) {
    setPast([...past.slice(-63), page])
    setFuture([])
    setPage(next)
    setError("")
    setFeedback(status)
    setProposed(undefined)
    setOverlay(undefined)
  }
  function save(delta: Partial<Draft>, status: string) {
    commit({ ...page, drafts: drafts.map((p, i) => (i === index ? { ...draft, ...delta } : p)) }, status)
  }
  function attempt(run: () => void) {
    clear()
    try {
      run()
    } catch (e) {
      setError(e instanceof Error ? e.message : "Unable to edit this district.")
    }
  }
  function history(redo = false) {
    if (pending) return
    const before = redo ? future : past,
      next = before.at(-1)
    if (!next) return
    if (redo) {
      setFuture(future.slice(0, -1))
      setPast([...past, page])
    } else {
      setFuture([...future, page])
      setPast(past.slice(0, -1))
    }
    setPage(next)
    setCompare(undefined)
    clear()
  }
  function choose(key: string) {
    if (pending) return
    clear()
    setPage({ ...page, id: key })
    if (overlay === "places") setOverlay(undefined)
  }
  function changeLayout(i: number) {
    if (i === compare) setCompare(index)
    setPage({ ...page, index: i, id: drafts[i].district.blocks.some((b) => b.id === id) ? id : "diner" })
    clear()
  }
  function move(key: string, x: number, y: number) {
    attempt(() => save({ district: edit(d, key, { x, y }) }, "Moved footprint · Protected from revisions"))
  }
  function revise() {
    attempt(() => {
      setProposed(reviseCoast(current))
      setCompare(undefined)
      setOverlay(undefined)
      setInspector(true)
    })
  }
  function enter() {
    if (different) onActivate(linkedRoom)
    setOverlay(undefined)
    onEnter()
  }
  function zoom(factor: number) {
    setCamera({ ...camera, zoom: Math.max(0.6, Math.min(4, camera.zoom * factor)) })
  }
  const showInspector = () => (narrow ? open("inspect") : setInspector(!inspector))
  const places = (
    <div className="divide-y divide-border">
      <div className="space-y-2 p-3">
        <SectionLabel>Places</SectionLabel>
        {landmarks.map((key, i) => {
          const Icon = signs[key as keyof typeof signs]
          return (
            <div key={key} className="flex items-center gap-1">
              <Button
                className="min-w-0 flex-1 justify-start"
                variant="bar"
                disabled={pending}
                onClick={() => choose(key)}
                data-on={id === key}
                aria-pressed={id === key}
              >
                <Icon />
                {["Public ferry", "Night diner", "Briefing room"][i]}
              </Button>
              {key === "diner" && (
                <IconButton label="Enter diner" icon={<ArrowUpRight />} disabled={pending} onClick={enter} />
              )}
            </div>
          )
        })}
      </div>
      <div className="space-y-2 p-3">
        <SectionLabel>Protected</SectionLabel>
        {["East bridge", "Hand street", ...d.blocks.filter((b) => d.locks.includes(b.id)).map(lotName)].map((label) => (
          <div key={label} className="flex items-center gap-2 type-chrome">
            <LockKeyhole className="size-3.5 text-link" />
            {label}
          </div>
        ))}
      </div>
      <div className="space-y-2 p-3">
        <SectionLabel>Blocks</SectionLabel>
        {d.blocks
          .filter((b) => !landmarks.includes(b.id))
          .map((b) => (
            <div className="flex items-center gap-1" key={b.id}>
              <Button
                size="sm"
                variant="bar"
                className="min-w-0 flex-1 justify-start"
                data-on={block.id === b.id}
                aria-pressed={block.id === b.id}
                disabled={pending}
                onClick={() => choose(b.id)}
              >
                {lotName(b)}
              </Button>
              {draft.note?.id === b.id ? (
                <MapPin className="size-3 text-attention" />
              ) : (
                d.manual.includes(b.id) && <Check className="size-3 text-primary" />
              )}
            </div>
          ))}
      </div>
    </div>
  )
  const quay = current.blocks[15],
    coastChange = keepQuay(current)
  const diff = (
    <div className="space-y-2">
      <SectionLabel>Waterfront only</SectionLabel>
      {coastChange ? (
        <p className="type-chrome">
          The quay is {current.locks.includes("quay") ? "locked" : "hand-edited"}. Keep it and reshape only the shore,
          or discard this preview.
        </p>
      ) : (
        <div className="type-chrome">
          <p>− {useNames[quay.use]} at south quay</p>
          <p className="text-primary">+ {useNames[d.blocks[15].use]} and new shoreline</p>
        </div>
      )}
      <p className="type-label text-muted-foreground">
        South shoreline reshaped · Hand edits retained · {current.manual.length}
      </p>
    </div>
  )
  const inspect = (
    <div className="divide-y divide-border">
      {pending && <div className="p-3">{diff}</div>}
      <div className="space-y-3 p-3">
        <SectionLabel trailing={"R" + d.revision}>Selection</SectionLabel>
        <div className="flex items-center gap-1">
          <div className="min-w-0 flex-1">
            <div className="type-title font-semibold">{lotName(block)}</div>
            <div className="type-label text-muted-foreground">
              {block.w} × {block.h} m · {block.x}, {block.y}
            </div>
          </div>
          <IconButton
            label={locked ? "Unlock block" : "Lock block"}
            aria-pressed={locked}
            disabled={pending}
            icon={locked ? <LockKeyhole /> : <LockKeyholeOpen />}
            onClick={() =>
              attempt(() => save({ district: lockBlock(d, block.id) }, locked ? "Block unlocked" : "Block protected"))
            }
          />
          <IconButton label="Mark this block" icon={<MapPin />} disabled={pending} onClick={() => open("note")} />
        </div>
        {draft.note?.id === id && <p className="break-words type-chrome text-muted-foreground">{draft.note.text}</p>}
        {id === "diner" && (
          <Button variant="outline" className="w-full" disabled={pending} onClick={enter}>
            <ArrowUpRight />
            Open diner
          </Button>
        )}
        {id === "briefing" && <p className="type-chrome text-muted-foreground">Private meeting space · Author view</p>}
        {id === "ferry" && (
          <p className="type-chrome text-muted-foreground">Public access via the south entrance and east landing.</p>
        )}
        <div className="flex items-center gap-1">
          {(
            [
              [ArrowLeft, "left", -5, 0],
              [ArrowUp, "up", 0, -5],
              [ArrowDown, "down", 0, 5],
              [ArrowRight, "right", 5, 0],
            ] as const
          ).map(([Icon, key, x, y]) => (
            <IconButton
              key={key}
              label={"Move block " + key}
              size="icon"
              icon={<Icon />}
              disabled={pending || locked}
              onClick={() => move(id, block.x + x, block.y + y)}
            />
          ))}
          <span className="ml-auto type-label text-muted-foreground">5 m</span>
        </div>
        {id.startsWith("plot-") && (
          <div className="flex flex-wrap gap-1">
            {uses.map((use) => (
              <Button
                key={use}
                variant="bar"
                size="sm"
                disabled={pending || locked || block.use === use}
                data-on={block.use === use}
                onClick={() => attempt(() => save({ district: edit(d, id, { use }) }, "Updated land use"))}
              >
                {useNames[use]}
              </Button>
            ))}
          </div>
        )}
      </div>
      <div className="space-y-2 p-3">
        <SectionLabel>Access check</SectionLabel>
        {["Ferry landing linked", "3 entrances connected", "Protected streets intact"].map((t) => (
          <div key={t} className="flex items-center gap-2 type-chrome">
            <CheckCircle2 className="size-3.5 text-success" />
            {t}
          </div>
        ))}
        <p className="type-label text-muted-foreground">Ferry → Diner → Briefing · {routeLength(d)} m</p>
      </div>
      <div className="space-y-2 p-3">
        <SectionLabel>Tonight’s pick</SectionLabel>
        <div className="type-title font-semibold">{quick(best.district)}</div>
        <p className="type-chrome text-muted-foreground">
          Shortest walk of the three at {routeLength(best.district)} m. {pitch[best.district.variant]}
        </p>
        {draft.pick !== undefined && (
          <div className="break-words type-chrome text-primary">Pinned · {draft.pick || quick(d)}</div>
        )}
      </div>
      <div className="space-y-2 p-3">
        <SectionLabel>Recipe</SectionLabel>
        <p className="type-chrome">
          {quick(d)} · Seed {d.seed}
        </p>
        <Button size="sm" variant="outline" className="w-full" disabled={pending} onClick={() => open("generate")}>
          <Shuffle />
          Generate layouts
        </Button>
      </div>
    </div>
  )
  const candidate = (other: District, editable: boolean) => (
    <div key={editable ? "active" : "reference"} className="flex min-h-0 min-w-0 flex-1 flex-col">
      {compare !== undefined && (
        <div className="flex h-8 shrink-0 items-center gap-1 overflow-x-auto whitespace-nowrap bg-card px-2 type-chrome">
          {editable
            ? letters[index] + " · " + quick(other)
            : drafts.map(
                (other, i) =>
                  i !== index && (
                    <Button key={i} size="xs" variant="bar" data-on={i === compare} onClick={() => setCompare(i)}>
                      {letters[i]}
                      {width >= 1230 && drafts.length === 3 && " · " + quick(other.district)}
                    </Button>
                  ),
              )}
        </div>
      )}
      <div className="min-h-0 flex-1 overflow-hidden">
        <DistrictMap
          district={other}
          selected={editable ? block.id : undefined}
          camera={camera}
          access={access}
          preview={pending}
          marked={editable ? draft.note?.id : undefined}
          onCamera={editable ? setCamera : undefined}
          onSelect={editable && !pending ? choose : undefined}
          onEdit={editable && !pending ? move : undefined}
          onEnter={editable && !pending ? enter : undefined}
        />
      </div>
    </div>
  )
  const descriptions = {
    generate: "Try a fresh waterfront or enter a seed to recreate a layout.",
    note: "One private map pin per layout. Excluded from export.",
    pin: "Your choice stays in this window.",
    places: "Waterfront",
    inspect: "Waterfront",
  }
  const dialogs = {
    generate: "Generate district designs",
    note: "Mark " + lotName(block),
    pin: "Pin " + quick(d),
    places: "Places",
    inspect: "Inspector",
  }
  if (tour || placeOpen)
    return (
      <>
        {tour && (
          <Walkthrough
            onReport={onReport}
            district={current}
            room={linkedRoom}
            initialCamera={camera}
            width={width}
            suspended={placeOpen}
            onPlace={() => setPlaceOpen(true)}
            linked={!!draft.binding}
            different={different}
            onClose={() => {
              setTour(false)
              requestAnimationFrame(() => startTour.current?.focus({ preventScroll: true }))
            }}
          />
        )}
        {placeOpen && (
          <Place
            key={opened}
            district={current}
            active={room}
            saved={draft.binding}
            width={width}
            validateRoom={validateRoom}
            onDirty={setPlaceDirty}
            onSave={(binding) => save({ binding }, "Place linked to " + roomLabel(binding.room))}
            onOpen={(copy) => {
              commit(
                {
                  index: 3,
                  drafts: [...drafts.slice(0, 3), { district: copy.district, binding: copy }],
                  id: "diner",
                },
                "Opened linked district and room",
              )
              onActivate(copy.room)
              setOpened((v) => v + 1)
              setTour(false)
              setCompare(undefined)
              setCamera(home)
            }}
            onClose={() => {
              setPlaceOpen(false)
              if (!tour) requestAnimationFrame(() => placeTrigger.current?.focus({ preventScroll: true }))
            }}
          />
        )}
      </>
    )
  return (
    <>
      <ViewHeader
        compact
        leading={
          onNew && (
            <Button size="sm" variant="bar" disabled={pending} onClick={onNew}>
              <Plus /> New
            </Button>
          )
        }
        title={phone ? "District" : "Waterfront / District"}
        icon={<Map />}
        summary={phone ? undefined : draft.binding ? "Linked · " + roomLabel(linkedRoom) : "Author study · $0"}
        primaryAction={{
          id: "review",
          label: "Review",
          icon: <Download />,
          disabled: pending,
          onSelect: () => open("review"),
        }}
        actions={[
          { id: "undo", label: "Undo", icon: <Undo2 />, disabled: pending || !past.length, onSelect: () => history() },
          {
            id: "redo",
            label: "Redo",
            icon: <Redo2 />,
            disabled: pending || !future.length,
            onSelect: () => history(true),
          },
          {
            id: "open",
            label: "Reopen district",
            icon: <FolderOpen />,
            disabled: pending,
            onSelect: () => open("open"),
          },
        ]}
      >
        <IconButton
          label="Places"
          icon={<PanelLeft />}
          aria-pressed={!narrow && palette}
          onClick={() => (narrow ? open("places") : setPalette(!palette))}
        />
        <Button ref={startTour} size="sm" variant="bar" disabled={pending} onClick={() => setTour(true)}>
          <Play />
          Walkthrough
        </Button>
        <Button ref={placeTrigger} size="sm" variant="bar" disabled={pending} onClick={() => setPlaceOpen(true)}>
          <BookOpen />
          Place
        </Button>
        <Button size="sm" variant="bar" disabled={pending} onClick={enter}>
          Diner
          <ArrowUpRight />
        </Button>
        <Button
          size="sm"
          variant="bar"
          disabled={pending}
          onClick={() => setCompare(compare !== undefined ? undefined : index === 0 ? 1 : 0)}
          data-on={compare !== undefined}
          aria-pressed={compare !== undefined}
        >
          <Columns2 />
          Compare
        </Button>
        <Button size="sm" variant="bar" disabled={pending} onClick={() => open("generate")}>
          <Shuffle />
          Generate
        </Button>
        <IconButton
          label="Inspector"
          icon={<PanelRight />}
          aria-pressed={!narrow && inspector}
          onClick={showInspector}
        />
      </ViewHeader>
      <div className="flex min-h-0 flex-1">
        {!narrow && palette && (
          <aside className="w-48 shrink-0 overflow-y-auto border-r border-border bg-card" aria-label="Places">
            {places}
          </aside>
        )}
        <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-desk">
          {different && (
            <div className="flex flex-wrap items-center gap-2 border-b border-border bg-card px-2 py-1 type-chrome">
              <span>Linked · {roomLabel(linkedRoom)}</span>
              <span className="text-muted-foreground">Open · {roomLabel(room)}</span>
              <Button className="ml-auto" size="sm" variant="bar" disabled={pending} onClick={() => setPlaceOpen(true)}>
                Choose revision
              </Button>
            </div>
          )}
          <div className="flex flex-wrap items-center gap-1 border-b border-border bg-card px-2 py-1.5">
            <Button size="sm" variant="bar" data-on={access} aria-pressed={access} onClick={() => setAccess(!access)}>
              <Footprints />
              Route
            </Button>
            <Button size="sm" variant="bar" disabled={pending} onClick={revise}>
              <Waves />
              Revise waterfront
            </Button>
            <div className="ml-auto flex items-center gap-1">
              <IconButton label="Zoom out" icon={<Minus />} disabled={camera.zoom <= 0.6} onClick={() => zoom(0.8)} />
              {!phone && (
                <span className="type-label tabular-nums text-muted-foreground">{Math.round(camera.zoom * 100)}%</span>
              )}
              <IconButton label="Zoom in" icon={<Plus />} disabled={camera.zoom >= 4} onClick={() => zoom(1.25)} />
              <IconButton label="Fit plan" icon={<Scan />} onClick={() => setCamera(home)} />
            </div>
          </div>
          <div className={phone ? "flex min-h-0 flex-1 flex-col gap-px" : "flex min-h-0 flex-1 gap-px"}>
            {candidate(d, true)}
            {compare !== undefined && candidate(drafts[compare].district, false)}
          </div>
          {pending ? (
            <div className="flex flex-wrap items-center gap-2 border-t border-border bg-card p-2">
              {narrow || !inspector ? diff : <span className="type-chrome">Preview · South quay</span>}
              <Button size="sm" className="ml-auto" variant="ghost" onClick={() => setProposed(undefined)}>
                Discard
              </Button>
              <Button size="sm" onClick={() => save({ district: d }, "Waterfront revised")}>
                <Check />
                {coastChange ? "Apply shoreline only" : "Apply change"}
              </Button>
            </div>
          ) : (
            <div className="flex min-h-9 items-center gap-2 border-t border-border px-2 type-label">
              {error ? (
                <span role="alert" className="text-destructive">
                  {error}
                </span>
              ) : (
                <span role="status" className="truncate text-muted-foreground">
                  {feedback || (phone ? "Drag to move" : "Drag a block or use arrows · Drag background to pan")}
                </span>
              )}
              {(error || feedback) && <IconButton label="Dismiss message" icon={<X />} onClick={clear} />}
              {(!inspector || narrow) && (
                <Button className="ml-auto" size="sm" variant="bar" onClick={showInspector}>
                  {lotName(block)} · Edit
                </Button>
              )}
            </div>
          )}
          <div className="space-y-1.5 border-t border-border bg-card p-2">
            <div className="flex items-center gap-2">
              <span className="type-chrome font-semibold">
                {letters[index]} · {quick(d)}
              </span>
              <span className="type-label text-muted-foreground">{routeLength(d)} m walk</span>
              <Button size="sm" variant="bar" className="ml-auto" disabled={pending} onClick={() => open("pin")}>
                <Pin />
                {draft.pick !== undefined ? "Pinned" : "Pin"}
              </Button>
            </div>
            <div className="flex gap-2">
              {drafts.map((p, i) => (
                <div
                  key={i}
                  className={`relative flex min-w-0 flex-1 items-center gap-2 rounded-md border p-1.5 ${i === index ? "border-link bg-link/5" : "border-border-raised bg-well"}`}
                >
                  <div className="h-12 min-w-0 flex-1">
                    <DistrictMap district={p.district} small />
                  </div>
                  <div className="min-w-0">
                    <div className="flex items-center gap-1 type-chrome">
                      {letters[i]}
                      {p.pick !== undefined && <Pin className="size-3 text-primary" />}
                    </div>
                    {!phone && <div className="truncate type-label text-muted-foreground">{quick(p.district)}</div>}
                  </div>
                  <Button
                    variant="link"
                    className="absolute inset-0 h-full w-full"
                    aria-label={"Choose " + quick(p.district) + (i === 3 ? " copy" : "")}
                    aria-pressed={i === index}
                    disabled={pending}
                    onClick={() => changeLayout(i)}
                  />
                </div>
              ))}
            </div>
          </div>
        </div>
        {!narrow && inspector && (
          <aside className="w-60 shrink-0 overflow-y-auto border-l border-border bg-card" aria-label="Inspector">
            {inspect}
          </aside>
        )}
      </div>
      {overlay === "review" || overlay === "open" ? (
        <DistrictReview
          district={d}
          mode={overlay}
          onOpen={(copy) => {
            commit(
              { index: 3, drafts: [...drafts.slice(0, 3), { district: copy }], id: "diner" },
              "Opened a validated district",
            )
            setCompare(undefined)
            setCamera(home)
          }}
          onClose={() => setOverlay(undefined)}
        />
      ) : (
        overlay && (
          <Dialog
            open
            onOpenChange={(v) => {
              if (!v) setOverlay(undefined)
            }}
          >
            <DialogContent
              width="md"
              initialFocus={
                overlay === "generate" ? seedField : overlay === "note" || overlay === "pin" ? noteField : undefined
              }
            >
              <DialogHeader>
                <DialogTitle>{dialogs[overlay]}</DialogTitle>
                <DialogDescription>{descriptions[overlay]}</DialogDescription>
              </DialogHeader>
              <DialogBody>
                {overlay === "places" ? (
                  places
                ) : overlay === "inspect" ? (
                  inspect
                ) : overlay === "generate" ? (
                  <div className="space-y-3">
                    <p className="type-chrome text-muted-foreground">
                      The bridge and hand-drawn street stay fixed. The seed shifts the avenues, blocks and shoreline.
                    </p>
                    <div className="flex items-center gap-2">
                      <span>Seed</span>
                      <Input
                        ref={seedField}
                        aria-label="District seed"
                        inputMode="numeric"
                        value={seed}
                        onChange={(e) => setSeed(e.target.value)}
                      />
                      <IconButton
                        label="Random seed"
                        icon={<Shuffle />}
                        onClick={() => setSeed(String(freshDistrictSeed(validSeed ? Number(seed) : d.seed)))}
                      />
                    </div>
                    {!validSeed ? (
                      <p role="alert">Use a whole number between 0 and 4294967295.</p>
                    ) : (
                      <div className="grid grid-cols-3 gap-2">
                        {initial(Number(seed)).drafts.map(({ district: map }) => (
                          <div key={map.variant} className="min-w-0 space-y-1">
                            <div className="aspect-[8/5] rounded-md bg-desk">
                              <DistrictMap district={map} small />
                            </div>
                            <p className="type-chrome font-medium">{quick(map)}</p>
                            <p className="type-label text-muted-foreground">{routeLength(map)} m walk</p>
                          </div>
                        ))}
                      </div>
                    )}
                    <p className="type-chrome">
                      Replaces district drafts in this window. Undo restores the old set. The diner interior stays
                      intact.
                    </p>
                  </div>
                ) : (
                  <Textarea
                    ref={noteField}
                    aria-label="Private note"
                    placeholder={overlay === "pin" ? "Why this layout?" : "What should change here?"}
                    value={note}
                    onChange={(e) => setNote(e.target.value)}
                  />
                )}
                {error && <p role="alert">{error}</p>}
              </DialogBody>
              {overlay === "generate" ? (
                <DialogFooter>
                  <Button
                    disabled={!validSeed}
                    onClick={() => {
                      commit(
                        { ...initial(Number(seed)), index: d.variant },
                        "Generated three districts · Seed " + Number(seed),
                      )
                      setCompare(undefined)
                      setCamera(home)
                    }}
                  >
                    <Shuffle />
                    Generate three
                  </Button>
                </DialogFooter>
              ) : (
                (overlay === "note" || overlay === "pin") && (
                  <DialogFooter>
                    {(overlay === "pin" ? draft.pick !== undefined : draft.note) && (
                      <Button
                        variant="outline"
                        onClick={() =>
                          save(overlay === "pin" ? { pick: undefined } : { note: undefined }, "Pin removed")
                        }
                      >
                        Remove
                      </Button>
                    )}
                    <Button
                      disabled={overlay === "note" && !note.trim()}
                      onClick={() =>
                        save(
                          overlay === "pin" ? { pick: note.trim() } : { note: { id: block.id, text: note.trim() } },
                          "Pinned in this window",
                        )
                      }
                    >
                      {overlay === "pin" ? "Pin choice" : "Save mark"}
                    </Button>
                  </DialogFooter>
                )
              )}
            </DialogContent>
          </Dialog>
        )
      )}
    </>
  )
}
