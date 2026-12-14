import { type ModuleWeb, type ViewProps, useAnchor, useEvent } from "@hollis-labs/surface-page/sdk"
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import {
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  Bot,
  CopyPlus,
  Trash2,
  Check,
  CheckCircle2,
  Columns2,
  Download,
  FolderOpen,
  Grid2X2,
  Layers3,
  Map,
  LockKeyhole,
  LockKeyholeOpen,
  Minus,
  PanelLeft,
  PanelRight,
  Plus,
  Redo2,
  Scan,
  Shuffle,
  Sparkles,
  Undo2,
  X,
  Waves,
  Footprints,
  Search,
  Pin,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import { IconButton } from "@/components/ui/icon-button"
import { Input } from "@/components/ui/input"
import { InputGroup, InputGroupInput, InputGroupAddon } from "@/components/ui/input-group"
import { Textarea } from "@/components/ui/textarea"
import { SectionLabel } from "@/components/ui/section-label"
import { Badge } from "@/components/ui/badge"
import { WindowScope } from "@/components/ui/window-scope"
import { DropZone } from "@/components/ui/drop-zone"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogBody,
  DialogFooter,
  DialogDescription,
} from "@/components/ui/dialog"
import { ViewHeader } from "@/components/ui/view-header"
import { NewDesign } from "./NewDesign"
import { readDraft } from "./linked"
import { freshSeed, useSuggestion } from "./useSuggestion"
import { DistrictEditor } from "./District"
import { parseDistrict, type District } from "./districtModel"
import { Plan, SampleIcon, label, home, type Piece, type Fixture, type Pack } from "./plan"

type Batch = { proposals: Pack[]; catalog: Fixture[] }
type Book = { packs: Pack[]; active: number; item: string; copies?: number[] }
type Overlay = "generate" | "review" | "open" | "palette" | "inspector" | "pin"
type Edit = { type?: string; x?: number; y?: number; locked?: boolean }
const initial: Book = { packs: [], active: 0, item: "lamp-west" }

const showError = (e: unknown) => (e instanceof Error ? e.message : "Unable to check the proposal.")
const moveStep = 0.5
const changeTitle = (change: string) => change.replace(/prop\.[a-z.]+/g, label)
function GameDesign({ api, desk, win }: ViewProps) {
  const [host, setHost] = useState<HTMLDivElement | null>(null)
  const [width, setWidth] = useState(0)
  const [catalog, setCatalog] = useState<Fixture[]>([])
  const [book, setBook] = useState(initial)
  const [past, setPast] = useState<Book[]>([])
  const [future, setFuture] = useState<Book[]>([])
  const [camera, setCamera] = useState(home)
  const [blue, setBlue] = useState(false)
  const [access, setAccess] = useState(true)
  const [compare, setCompare] = useState<number>()
  const [palette, setPalette] = useState(true)
  const [inspector, setInspector] = useState(true)
  const [overlay, setOverlay] = useState<Overlay>()
  const [seed, setSeed] = useState("84")
  const [landing, setLanding] = useState(true)
  const [started, setStarted] = useState(false)
  const [templates, setTemplates] = useState<Pack[]>([])
  const [start, setStart] = useState<{ variant: number; asset?: District; clone?: boolean; nonce: number }>()
  const [exploring, setExploring] = useState(true)
  const [showDistrict, setShowDistrict] = useState(false)
  const [districtDirty, setDistrictDirty] = useState(false)
  const districtGeneration = useRef<string | undefined>(undefined)
  const report = useCallback(
    (d: District | Pack, id: string, ready = false) => {
      if (showDistrict && !landing) {
        const generation = ready && win.focused ? crypto.randomUUID() : undefined
        districtGeneration.current = generation
        desk.report(win.id, {
          kind: "data",
          ref:
            "proposal" in d
              ? "gamedesign:" + d.proposal.id
              : "gamedesign:district:" + d.seed + "-" + d.variant + "-" + d.revision,
          selection: id,
          extra: generation ? { generation, phase: "district" } : { busy: "review" },
        })
      }
    },
    [desk, win.id, win.focused, showDistrict, landing],
  )
  const [filter, setFilter] = useState("")
  const [pending, setPending] = useState<{ pack: Pack; reason?: string }>()
  const [dragging, setDragging] = useState(false)
  const [pin, setPin] = useState<{ id: string; index: number; note: string }>()
  const [note, setNote] = useState("")
  const [feedback, setFeedback] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState("")
  const [attempt, setAttempt] = useState(0)
  const search = useRef<HTMLInputElement>(null)
  const stage = useAnchor(win, "plan", "The editable room")
  const tray = useAnchor(win, "candidates", "Furnishing proposals")
  const { active, packs, item } = book
  const code = (i: number) =>
    book.copies?.includes(i) ? "Copy " + i : i < 26 ? String.fromCharCode(65 + i) : String(i + 1)
  const current = packs[active]
  const pack = pending?.pack ?? current
  const room = pack?.objects[0].payload
  const selected =
    room?.items.find((p) => p.id === item) ?? room?.items.find((p) => p.id === "lamp-west") ?? room?.items[0]
  const locked = selected && pack.proposal.protectedIds.includes(selected.id)
  const pinned = packs.findIndex((p, i) => pin?.index === i && p.proposal.id === pin.id)
  const narrow = width < 925
  const phone = width < 610
  const readonly = !!busy || !!pending
  const checkedSeed = /^\d{1,10}$/.test(seed) && Number(seed) <= 4294967295
  useEffect(() => {
    if (!host) return
    const ro = new ResizeObserver(([r]) => setWidth(r.contentRect.width))
    ro.observe(host)
    return () => ro.disconnect()
  }, [host])
  useEffect(() => {
    const controller = new AbortController()
    setError("")
    api
      .get<Batch>("proposals?seed=84", { signal: controller.signal })
      .then((batch) => {
        if (controller.signal.aborted) return
        setTemplates(batch.proposals)
        setCatalog(batch.catalog)
        setBook({ ...initial, packs: batch.proposals })
      })
      .catch((e) => {
        if (!controller.signal.aborted) setError(showError(e))
      })
    return () => controller.abort()
  }, [api, attempt])
  const editingField = () =>
    !!host?.contains(document.activeElement) &&
    !!document.activeElement?.matches("input, textarea, [contenteditable=true]")
  useEvent("gamedesign.navigate", (event) => {
    const request = event.data as { window?: string; generation?: string; target?: string; id?: string } | undefined
    if (
      event.topic !== "gamedesign.navigate" ||
      !request ||
      request.window !== win.id ||
      editingField() ||
      request.target !== "room" ||
      request.id ||
      !showDistrict ||
      landing ||
      !districtGeneration.current ||
      request.generation !== districtGeneration.current ||
      document.hidden ||
      !win.focused ||
      !desk.windows().some((w) => w.id === win.id && w.focused)
    )
      return
    districtGeneration.current = undefined
    setShowDistrict(false)
  })
  const checking = useSuggestion({
    desk,
    api,
    win,
    catalog,
    draft: showDistrict && !landing ? undefined : current,
    selection: landing ? undefined : selected,
    slot: active,
    editingField,
    navigate: (target, id) => {
      if (target === "district") {
        setStarted(true)
        setShowDistrict(true)
        setLanding(false)
      } else if (id) setBook({ ...book, item: id })
    },
    phase: landing ? "new" : exploring ? "explore" : "refine",
    accept: (next, i, edit, base) => {
      if (edit) replace(next[i], next[i].proposal.selectedRegion)
      else begin(next, i, started || base ? "Agent draft · Undo to go back" : "Room ready", false, base)
      return edit || !!base || started
    },
    suspended: readonly || !!overlay || dragging || compare !== undefined,
    preview: (next, reason) => {
      clear()
      setPending({ pack: next, reason })
    },
    reject: (reason) => setError("Agent suggestion declined · " + reason),
  })
  useEffect(() => {
    desk.setDirty(win.id, districtDirty || past.length > 0 || !!pending || !!pin)
  }, [desk, win.id, past.length, pending, pin, districtDirty])
  function clear() {
    setError("")
    setFeedback("")
  }
  function open(mode: Overlay) {
    clear()
    if (mode === "generate") setSeed(String(freshSeed(current.proposal.seed)))
    setOverlay(mode)
  }
  function commit(next: Book, status: string) {
    setPast((entries) => [...entries.slice(-63), book])
    setFuture([])
    setBook(next)
    setPending(undefined)
    setFeedback(status)
    setError("")
  }
  function undo(redo = false) {
    const source = redo ? future : past
    const next = source.at(-1)
    if (!next || readonly) return
    if (redo) {
      setFuture(source.slice(0, -1))
      setPast([...past, book])
    } else {
      setPast(source.slice(0, -1))
      setFuture([...future, book])
    }
    setBook(next)
    setCompare(undefined)
    clear()
  }
  function replace(next: Pack, id: string) {
    commit(
      {
        ...book,
        item: id,
        packs: packs.map((p, i) => (i === active ? next : p)),
      },
      changeTitle(next.proposal.changes.at(-1) ?? "Revision applied"),
    )
  }
  function pick(i: number) {
    if (readonly) return
    setBook({
      ...book,
      active: i,
      item: packs[i].objects[0].payload.items.some((p) => p.id === item) ? item : "lamp-west",
    })
    if (i === compare) setCompare(active)
    clear()
  }
  async function task(title: string, run: () => Promise<void>) {
    if (busy) return
    clear()
    setBusy(title)
    try {
      await run()
    } catch (e) {
      setError(showError(e))
    } finally {
      setBusy("")
    }
  }
  function revise(p: Piece, edit: Edit = {}, preview = false) {
    if (readonly) return
    setBook({ ...book, item: p.id })
    void task("Checking placement", async () => {
      const next = await api.post<Pack>("revise", {
        pack: current,
        id: p.id,
        ...edit,
      })
      if (preview) {
        setCompare(undefined)
        setPending({ pack: next })
        setOverlay(undefined)
        setInspector(true)
      } else replace(next, p.id)
    })
  }
  function chooseNew() {
    clear()
    setLanding(true)
  }
  function begin(next: Pack[], i: number, message: string, clone = false, base?: Pack) {
    const page = { packs: next, active: i, item: next[i].proposal.selectedRegion, copies: clone ? [i] : [] }
    clear()
    if (base && !started) {
      setPast([{ ...initial, packs: [base] }])
      setBook(page)
      setFeedback(message)
    } else if (started) commit(page, message)
    else {
      setBook(page)
      setFeedback(message)
    }
    setStarted(true)
    setLanding(false)
    setShowDistrict(false)
    setExploring(true)
    setCamera(home)
    setCompare(undefined)
    setFilter("")
    setOverlay(undefined)
  }
  function beginDistrict(variant: number, asset?: District, clone?: boolean) {
    clear()
    setStarted(true)
    setLanding(false)
    setShowDistrict(true)
    setStart((prev) => ({ variant, asset, clone, nonce: (prev?.nonce ?? 0) + 1 }))
  }
  function editFloor(edit: { op: "add" | "remove"; type?: string; id?: string; x?: number; y?: number }) {
    if (readonly || !exploring) return
    void task("Checking placement", async () => {
      const next = await api.post<Pack>("explore", { pack: current, edits: [edit] })
      replace(next, next.proposal.selectedRegion)
      setOverlay(undefined)
    })
  }
  function dropPiece(type: string, x: number, y: number) {
    const f = catalog.find((p) => p.type === type)
    if (!f) return
    const snap = (v: number, size: number, edge: number) =>
      Math.min(edge - size, Math.max(0, Math.round((v - size / 2) * 4) / 4))
    editFloor({ op: "add", type, x: snap(x, f.w, 12), y: snap(y, f.h, 8) })
  }
  function askAgent() {
    void desk.run("agent.toggle", { open: true }).catch(() => setError("The embedded agent panel could not be opened."))
  }
  function swap(p: Piece, type: string) {
    if (catalog.some((f) => f.type === type)) revise(p, { type }, !exploring)
  }
  function nudge(x: number, y: number) {
    revise(selected, {
      x: selected.x + x * moveStep,
      y: selected.y + y * moveStep,
    })
  }
  async function generate() {
    if (!checkedSeed) return
    await task("Building three layouts", async () => {
      const batch = await api.get<Batch>("proposals?seed=" + Number(seed))
      setCatalog(batch.catalog)
      commit({ ...initial, packs: batch.proposals }, "Generated three layouts")
      setCompare(undefined)
      setOverlay(undefined)
      setCamera(home)
    })
  }
  async function reopen(files: File[], clone = false) {
    await task("Checking pack", async () => {
      if (files.length !== 1 || files[0].size > 128 * 1024) throw Error("Choose one JSON pack under 128 KiB.")
      if (landing) {
        const raw = readDraft(await files[0].text(), "design file")
        if (raw && typeof raw === "object" && "kind" in raw && raw.kind === "waterfront-district") {
          const d = parseDistrict(raw)
          beginDistrict(d.variant, d, clone)
          return
        }
      }
      // Send the original bytes. JSON.parse would collapse duplicate keys before validation.
      const response = await fetch(api.url("validate"), {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: files[0],
      })
      if (!response.ok) {
        const reason = await response.json().catch(() => null)
        throw Error(reason?.error ?? "Cannot validate the selected file.")
      }
      const copy: Pack = await response.json()
      if (landing) {
        begin(
          clone ? [copy, copy] : [copy],
          clone ? 1 : 0,
          clone ? "Editing a copy · A keeps the original" : "Opened a working copy",
          clone,
        )
        return
      }
      const i = packs.findIndex((p) => p.proposal.id === copy.proposal.id)
      if (i !== -1) {
        pick(i)
        setFeedback("Already open · selected existing proposal")
      } else
        commit(
          { ...book, active: packs.length, packs: [...packs, copy], item: copy.proposal.selectedRegion },
          "Opened a validated copy",
        )
      setCamera(home)
      setCompare(undefined)
      setOverlay(undefined)
    })
  }
  async function download() {
    await task("Validating export", async () => {
      const checked = await api.post<Pack>("validate", current)
      if (checked.proposal.id !== current.proposal.id) throw Error("Revision changed. Review the updated pack.")
      const data = new Blob([JSON.stringify(checked, null, 2) + "\n"], {
        type: "application/json",
      })
      const a = document.createElement("a")
      a.href = URL.createObjectURL(data)
      a.download = checked.proposal.id + ".json"
      a.click()
      setTimeout(() => URL.revokeObjectURL(a.href), 10000)
      setFeedback("Validated · download requested")
      setOverlay(undefined)
    })
  }
  if (!current)
    return (
      <div className="flex h-full items-center justify-center gap-2 type-body">
        {error ? (
          <>
            <span role="alert">{error}</span>
            <Button onClick={() => setAttempt((v) => v + 1)}>Retry</Button>
          </>
        ) : (
          "Opening the waterfront study…"
        )}
      </div>
    )
  const { proposal } = pack
  const visible = catalog.filter((p) => label(p.type).toLowerCase().includes(filter.trim().toLowerCase()))
  const showPalette = () => (narrow ? open("palette") : setPalette(!palette))
  const showInspector = () => (narrow ? open("inspector") : setInspector(!inspector))
  const selectionName = selected ? label(selected.type) : "Empty room"
  const priorPiece = current.objects[0].payload.items.find((p) => p.id === selected?.id) ?? selected
  const title = pack.objects[0].title
  const compareIndex = compare !== undefined && compare !== active ? compare : undefined
  const options = (
    <div className="space-y-3 p-3">
      <SectionLabel trailing={catalog.length}>Furnishings</SectionLabel>
      <InputGroup>
        <InputGroupAddon>
          <Search />
        </InputGroupAddon>
        <InputGroupInput
          ref={search}
          aria-label="Find a furnishing"
          placeholder="Find a piece…"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Escape" && filter) {
              e.preventDefault()
              e.stopPropagation()
              setFilter("")
            }
          }}
        />
      </InputGroup>
      <div className="type-label text-muted-foreground">
        {exploring
          ? "Click to add, drag to place or drop onto a piece to swap."
          : selected
            ? "Preview a replacement for " + selectionName + "."
            : "Switch to Explore to add pieces."}
      </div>
      <div className="divide-y divide-border">
        {visible.map((p) => (
          <div key={p.type} className="relative flex items-center gap-3 py-2">
            <SampleIcon piece={p} />
            <div className="min-w-0 flex-1">
              <div className="type-chrome font-medium">{label(p.type)}</div>
              <div className="type-label text-muted-foreground">
                {p.w} × {p.h} m
              </div>
            </div>
            {exploring ? (
              <Plus className="size-3.5 text-muted-foreground" />
            ) : (
              p.type === selected?.type && <Check className="size-3.5 text-success" />
            )}
            <Button
              variant="link"
              className="absolute inset-0 h-full w-full"
              aria-label={(exploring ? "Add " : "Replace with ") + label(p.type)}
              disabled={readonly || (!exploring && (!selected || locked))}
              draggable
              onDragStart={(e) => {
                setDragging(true)
                e.dataTransfer.effectAllowed = "copy"
                e.dataTransfer.setData("application/x-studio-piece", p.type)
              }}
              onDragEnd={() => setDragging(false)}
              onClick={() => (exploring ? editFloor({ op: "add", type: p.type }) : swap(selected, p.type))}
            />
          </div>
        ))}
        {!visible.length && (
          <Button variant="ghost" onClick={() => setFilter("")}>
            Clear search
          </Button>
        )}
      </div>
    </div>
  )
  const inspection = !selected ? (
    <div className="space-y-3 p-4">
      <SectionLabel>Empty room</SectionLabel>
      <p className="type-body text-muted-foreground">
        Start with a furnishing or describe your layout to the agent. The south entrance stays clear.
      </p>
      <Button size="sm" variant="outline" onClick={askAgent}>
        <Bot /> Ask agent
      </Button>
    </div>
  ) : (
    <div className="divide-y divide-border">
      <div className="space-y-3 p-3">
        <SectionLabel
          trailing={
            <Badge tone="success" size="xs">
              r{proposal.revision}
            </Badge>
          }
        >
          Selection
        </SectionLabel>
        <div className="flex items-center gap-2">
          <SampleIcon piece={selected} />
          <div className="min-w-0 grow">
            <div className="type-title font-medium">{selectionName}</div>
            <div className="truncate type-label text-muted-foreground">{selected.id}</div>
          </div>
          <IconButton
            label={locked ? "Unlock furnishing" : "Lock furnishing"}
            aria-pressed={locked}
            icon={locked ? <LockKeyhole /> : <LockKeyholeOpen />}
            disabled={readonly}
            onClick={() => revise(selected, { locked: !locked })}
          />
        </div>
        <div className="grid grid-cols-2 gap-3 type-label text-muted-foreground">
          <div>
            Position
            <p className="type-body tabular-nums text-foreground">
              {+selected.x.toFixed(3)}, {+selected.y.toFixed(3)} m
            </p>
          </div>
          <div>
            Size
            <p className="type-body text-foreground">
              {selected.w} × {selected.h} m
            </p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-1">
          {(
            [
              [ArrowLeft, "left", -1, 0],
              [ArrowUp, "up", 0, -1],
              [ArrowDown, "down", 0, 1],
              [ArrowRight, "right", 1, 0],
            ] as const
          ).map(([Icon, name, x, y]) => (
            <IconButton
              key={name}
              size="icon"
              label={"Move " + name}
              icon={<Icon />}
              disabled={readonly || locked}
              onClick={() => nudge(x, y)}
            />
          ))}
          <span className="ml-auto type-label text-muted-foreground">½ m</span>
        </div>
        <Button
          variant="outline"
          className="w-full"
          onClick={() => revise(selected, {}, true)}
          disabled={readonly || locked}
        >
          <Sparkles />
          Revise selection
        </Button>
        {exploring && (
          <Button
            variant="ghost"
            size="sm"
            className="w-full"
            disabled={readonly || locked}
            onClick={() => editFloor({ op: "remove", id: selected.id })}
          >
            <Trash2 /> Remove furnishing
          </Button>
        )}
      </div>
      <div className="space-y-2 p-3">
        <SectionLabel>Constraints</SectionLabel>
        {proposal.constraints.map((c, i) => (
          <div key={c} className="flex items-center gap-2 type-chrome">
            {i === 0 ? (
              <LockKeyhole className="size-3.5 text-link" />
            ) : (
              <CheckCircle2 className="size-3.5 text-success" />
            )}
            {c}
          </div>
        ))}
        {proposal.protectedIds.slice(2).map((id) => (
          <div key={id} className="flex items-center gap-2 type-chrome">
            <LockKeyhole className="size-3.5 text-link" />
            {id}
          </div>
        ))}
      </div>
      <div className="space-y-2 p-3">
        <SectionLabel>Change history</SectionLabel>
        {proposal.changes
          .slice(-4)
          .reverse()
          .map((change, i) => (
            <div className="flex gap-2 type-label" key={proposal.revision - i}>
              <span className="text-muted-foreground">r{proposal.revision - i}</span>
              <span className="min-w-0 break-words">{changeTitle(change)}</span>
            </div>
          ))}
      </div>
      <div className="space-y-3 p-3">
        <SectionLabel>Recipe</SectionLabel>
        <p className="type-body text-muted-foreground">{pack.objects[1].payload.summary}</p>
        <Button size="sm" variant="outline" disabled={readonly} onClick={() => open("generate")}>
          <Shuffle />
          Seed {proposal.seed}
        </Button>
      </div>
    </div>
  )
  function preview(p: Pack, editable: boolean) {
    return (
      <div key={editable ? "editor" : "reference"} className="relative flex min-h-0 min-w-0 flex-1 flex-col">
        {compareIndex !== undefined && (
          <div className="flex h-8 shrink-0 items-center gap-1 overflow-x-auto bg-card px-2 type-chrome whitespace-nowrap">
            {editable ? (
              <span>
                {code(active)} · {title}
              </span>
            ) : (
              packs.map(
                (other, i) =>
                  i !== active && (
                    <Button variant="bar" data-on={i === compareIndex} size="xs" key={i} onClick={() => setCompare(i)}>
                      {code(i)}
                      {width >= 1180 && packs.length === 3 && " · " + other.objects[0].title}
                    </Button>
                  ),
              )
            )}
          </div>
        )}
        <div className="min-h-0 flex-1 overflow-hidden">
          <Plan
            pack={p}
            camera={camera}
            blue={blue}
            access={access}
            selected={editable ? selected?.id : undefined}
            disabled={readonly}
            onCamera={editable ? setCamera : undefined}
            onChoose={
              editable
                ? (piece) => {
                    if (!readonly) {
                      setBook({ ...book, item: piece.id })
                      clear()
                    }
                  }
                : undefined
            }
            onGesture={editable ? setDragging : undefined}
            onMove={editable ? (piece, x, y) => revise(piece, { x, y }) : undefined}
            onSwap={editable ? swap : undefined}
            onAdd={editable && exploring ? dropPiece : undefined}
          />
        </div>
      </div>
    )
  }
  function modalBody(): ReactNode {
    switch (overlay) {
      case "palette":
        return options
      case "inspector":
        return inspection
      case "generate":
        return (
          <div className="space-y-3">
            <div className="space-y-1 rounded-md border border-border bg-well p-3">
              <SectionLabel>Instructions</SectionLabel>
              <p className="type-body">
                Furnish the 12 × 8 m waterfront diner three ways. Keep the shell and south entrance fixed and the
                central aisle open.
              </p>
            </div>
            <p>
              Inputs · {proposal.provenance.inputs.join(" · ")} · {proposal.provenance.kitRevision}
            </p>
            <p>New seeds vary the arrangement. Reuse a seed to reproduce the same layouts.</p>
            <div className="flex items-center gap-2">
              <span>Seed</span>
              <Input
                aria-label="Layout seed"
                inputMode="numeric"
                value={seed}
                onChange={(e) => setSeed(e.target.value)}
              />
              <IconButton
                label="Random seed"
                icon={<Shuffle />}
                onClick={() => setSeed(String(crypto.getRandomValues(new Uint32Array(1))[0]))}
              />
            </div>
            {!checkedSeed && <p role="alert">Enter a whole number from 0 to 4294967295.</p>}
            <p className="type-chrome text-muted-foreground">
              Replaces the open drafts in this window. Undo restores your previous set.
            </p>
          </div>
        )
      case "open":
        return (
          <DropZone
            state={busy ? "busy" : "idle"}
            label="Choose a pack"
            description="Drop one JSON file here. Studio checks it before opening a detached copy."
            onFiles={(files) => void reopen(files)}
          />
        )
      case "pin":
        return (
          <div className="space-y-2">
            <Textarea
              aria-label="Choice rationale"
              placeholder="Why does this layout work?"
              value={note}
              onChange={(e) => setNote(e.target.value)}
            />
            <p className="type-label text-muted-foreground">
              The pin and note stay in this window. Excluded from the pack.
            </p>
          </div>
        )
      case "review":
        return (
          <div className="space-y-3">
            <div className="flex items-center gap-3 rounded-md border border-border bg-well p-3">
              <div className="h-20 w-28 shrink-0">
                <Plan small pack={pack} />
              </div>
              <div className="min-w-0">
                <div className="type-title font-semibold">{title}</div>
                <p className="type-chrome">
                  Seed {proposal.seed} · r{proposal.revision}
                </p>
                <p className="break-all type-meta text-muted-foreground">{proposal.id}</p>
              </div>
            </div>
            <SectionLabel>Included together</SectionLabel>
            <div className="space-y-1">
              <p className="flex items-center gap-2">
                <Check className="size-4 text-success" />
                Room · Editable geometry
              </p>
              <p className="flex items-center gap-2">
                <Check className="size-4 text-success" />
                Furnishing set · {room.items.length} pieces
              </p>
            </div>
            <p className="type-chrome text-muted-foreground">
              {pack.objects[1].payload.items.map((r) => r.quantity + " × " + label(r.type)).join(" · ")}
            </p>
            <p className="type-chrome">Protected · {proposal.protectedIds.join(", ")}</p>
            <p className="type-chrome">
              Recipe · {proposal.provenance.generator} · {proposal.provenance.kitRevision}
            </p>
            <p className="type-chrome text-muted-foreground">
              Player-safe JSON · {proposal.provenance.usage} No private notes or play state.
            </p>
          </div>
        )
    }
  }
  const transient = busy || error || (checking ? "Checking agent suggestion…" : feedback)
  const status = (
    <div className="flex min-w-0 items-center gap-2 type-chrome">
      {error ? (
        <span role="alert" className="break-words text-destructive">
          {error}
        </span>
      ) : (
        <span role="status" className="min-w-0 truncate text-muted-foreground">
          {transient}
        </span>
      )}
      {!busy && <IconButton label="Dismiss message" icon={<X />} onClick={clear} />}
    </div>
  )
  const modes = {
    generate: "Generate alternatives",
    review: "Export a copy",
    open: "Reopen a pack",
    palette: "Furnishings",
    inspector: "Inspector",
    pin: "Pin " + title,
  }
  const zoom = (factor: number) =>
    setCamera({
      ...camera,
      zoom: Math.max(0.5, Math.min(3, camera.zoom * factor)),
    })
  return (
    <div ref={setHost} className="relative flex h-full min-h-0 min-w-0 flex-col bg-background text-foreground">
      <WindowScope container={host}>
        {landing && (
          <NewDesign
            rooms={templates}
            width={width}
            busy={!!busy || checking}
            error={error}
            onRoom={(i) =>
              i === "blank"
                ? void task("Opening empty room", async () =>
                    begin([await api.get<Pack>("blank?seed=" + freshSeed())], 0, ""),
                  )
                : begin(templates, i, "")
            }
            onDistrict={(i) => beginDistrict(i)}
            onFile={(file, clone) => void reopen([file], clone)}
            onResume={
              started
                ? () => {
                    clear()
                    setLanding(false)
                  }
                : undefined
            }
            onAgent={askAgent}
          />
        )}
        <div className={!landing && showDistrict ? "flex flex-1 min-h-0 flex-col" : "hidden"}>
          <DistrictEditor
            start={start}
            onNew={chooseNew}
            width={width}
            room={current}
            validateRoom={(data) => api.post<Pack>("validate", data)}
            onActivate={(copy) => {
              if (copy.proposal.id === current.proposal.id) return
              const existing = packs.findIndex((r) => r.proposal.id === copy.proposal.id)
              if (existing >= 0) pick(existing)
              else
                commit(
                  { ...book, active: packs.length, packs: [...packs, copy], item: copy.proposal.selectedRegion },
                  "Opened linked interior",
                )
              setCompare(undefined)
              setCamera(home)
            }}
            onEnter={() => setShowDistrict(false)}
            onDirty={setDistrictDirty}
            onReport={report}
          />
        </div>
        {!landing && !showDistrict && (
          <div className="flex flex-1 min-h-0 flex-col">
            <ViewHeader
              compact
              title={narrow ? "Diner" : "Waterfront / Diner"}
              icon={<Waves />}
              leading={
                <Button variant="bar" size="sm" onClick={chooseNew} disabled={readonly}>
                  <Plus /> New
                </Button>
              }
              primaryAction={{
                id: "review",
                label: "Export",
                icon: <Download />,
                onSelect: () => open("review"),
                disabled: readonly,
              }}
              actions={[
                {
                  id: "undo",
                  label: "Undo",
                  icon: <Undo2 />,
                  onSelect: () => undo(),
                  disabled: readonly || !past.length,
                },
                {
                  id: "redo",
                  label: "Redo",
                  icon: <Redo2 />,
                  onSelect: () => undo(true),
                  disabled: readonly || !future.length,
                },
                {
                  id: "open",
                  label: "Reopen pack",
                  icon: <FolderOpen />,
                  onSelect: () => open("open"),
                  disabled: readonly,
                },
              ]}
            >
              <Button size="sm" variant="bar" disabled={readonly} onClick={() => setShowDistrict(true)}>
                <Map />
                <span className={phone ? "sr-only" : undefined}>District</span>
              </Button>
              <IconButton
                label="Palette"
                icon={<PanelLeft />}
                aria-pressed={!narrow && palette}
                onClick={showPalette}
              />
              <Button
                size="sm"
                variant="bar"
                data-on={compareIndex !== undefined}
                aria-pressed={compareIndex !== undefined}
                disabled={readonly || packs.length < 2}
                onClick={() => setCompare(compareIndex !== undefined ? undefined : active === 0 ? 1 : 0)}
              >
                <Columns2 />
                <span className={phone ? "sr-only" : undefined}>Compare</span>
              </Button>
              <Button size="sm" variant="bar" disabled={readonly} onClick={() => open("generate")}>
                <Shuffle />
                Generate
              </Button>
              <Button size="sm" variant="bar" onClick={askAgent}>
                <Bot />
                <span className={phone ? "sr-only" : undefined}>Open agent</span>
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
                <aside
                  aria-label="Furnishings palette"
                  className="w-48 shrink-0 overflow-y-auto border-r border-border bg-card"
                >
                  {options}
                </aside>
              )}
              <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-desk">
                <div className="flex flex-wrap items-center gap-1 border-b border-border bg-card px-2 py-1.5">
                  <div className="flex gap-0.5 border-r border-border pr-2 mr-1">
                    <Button
                      size="sm"
                      variant="bar"
                      disabled={readonly}
                      data-on={exploring}
                      aria-pressed={exploring}
                      onClick={() => {
                        clear()
                        setExploring(true)
                      }}
                    >
                      Explore
                    </Button>
                    <Button
                      size="sm"
                      variant="bar"
                      disabled={readonly || !selected}
                      data-on={!exploring}
                      aria-pressed={!exploring}
                      onClick={() => {
                        clear()
                        setExploring(false)
                      }}
                    >
                      Refine
                    </Button>
                  </div>
                  <Button size="sm" variant="bar" aria-pressed={!blue} data-on={!blue} onClick={() => setBlue(false)}>
                    <Layers3 />
                    <span className={phone ? "sr-only" : undefined}>Top-down</span>
                  </Button>
                  <Button size="sm" variant="bar" aria-pressed={blue} data-on={blue} onClick={() => setBlue(true)}>
                    <Grid2X2 />
                    <span className={phone ? "sr-only" : undefined}>Blueprint</span>
                  </Button>
                  <IconButton
                    label="Show clear aisle and token scale"
                    icon={<Footprints />}
                    aria-pressed={access}
                    onClick={() => setAccess(!access)}
                  />
                  <div className="ml-auto flex items-center gap-1">
                    <IconButton
                      label="Zoom out"
                      icon={<Minus />}
                      disabled={camera.zoom <= 0.5}
                      onClick={() => zoom(0.8)}
                    />
                    {!phone && (
                      <span className="type-label tabular-nums text-muted-foreground">
                        {Math.round(camera.zoom * 100)}%
                      </span>
                    )}
                    <IconButton
                      label="Zoom in"
                      icon={<Plus />}
                      disabled={camera.zoom >= 3}
                      onClick={() => zoom(1.25)}
                    />
                    <IconButton label="Fit plan" icon={<Scan />} onClick={() => setCamera(home)} />
                  </div>
                </div>
                <div
                  ref={stage}
                  className={phone ? "flex min-h-0 flex-1 flex-col gap-px" : "flex min-h-0 flex-1 gap-px"}
                >
                  {preview(pack, true)}
                  {compareIndex !== undefined && preview(packs[compareIndex], false)}
                </div>
                {pending && selected ? (
                  <div className="flex flex-wrap items-center gap-2 border-t border-border bg-card p-2">
                    <div className={phone && pending.reason ? "w-full min-w-0" : "min-w-0 flex-1"} role="status">
                      <p className="flex flex-wrap items-center gap-1 type-chrome font-medium">
                        {pending.reason && <Bot className="size-4 text-primary" />}
                        {pending.reason ? "Agent preview" : "Preview"} · {selected.id}
                      </p>
                      {pending.reason && (
                        <p className="max-h-24 overflow-y-auto break-words type-chrome">{pending.reason}</p>
                      )}
                      <p className="type-label text-muted-foreground">
                        {priorPiece.type !== selected.type
                          ? label(priorPiece.type) + " → " + selectionName
                          : selectionName}
                        {priorPiece.x !== selected.x || priorPiece.y !== selected.y
                          ? " · (" +
                            priorPiece.x +
                            ", " +
                            priorPiece.y +
                            ") → (" +
                            selected.x +
                            ", " +
                            selected.y +
                            ") m"
                          : " · Only this item"}
                      </p>
                    </div>
                    <Button className="ml-auto" size="sm" variant="ghost" onClick={() => setPending(undefined)}>
                      {pending.reason ? "Dismiss" : "Discard"}
                    </Button>
                    <Button size="sm" onClick={() => replace(pending.pack, selected.id)}>
                      <Check />
                      {pending.reason ? "Apply" : "Apply change"}
                    </Button>
                  </div>
                ) : (
                  <div className="flex min-h-9 flex-wrap items-center justify-between gap-2 border-t border-border bg-well px-2 py-1">
                    {transient ? (
                      status
                    ) : (
                      <>
                        <span className="flex min-w-0 items-center gap-1.5 type-label text-muted-foreground">
                          <LockKeyhole className="size-3 text-link" />
                          12 × 8 m · Locked shell
                        </span>
                        {!phone && (
                          <span className="type-label text-muted-foreground">
                            {exploring
                              ? "You and the agent edit directly · Undo anytime"
                              : "Review agent suggestions before applying"}
                          </span>
                        )}
                      </>
                    )}
                    {(!inspector || narrow) && !transient && (
                      <Button size="sm" variant="bar" onClick={showInspector}>
                        {selectionName} · Edit
                      </Button>
                    )}
                  </div>
                )}
                <div ref={tray} className="space-y-1.5 border-t border-border bg-card p-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="type-chrome font-semibold">
                      {code(active)} · {title}
                    </span>
                    <span className="type-label text-muted-foreground">
                      {room.items.length} pieces · Seed {proposal.seed}
                    </span>
                    <Button
                      size="xs"
                      variant="bar"
                      disabled={readonly}
                      onClick={() => {
                        commit(
                          {
                            ...book,
                            active: packs.length,
                            packs: [...packs, current],
                            copies: [...(book.copies ?? []), packs.length],
                          },
                          "Editing a copy · Original preserved",
                        )
                        setExploring(true)
                        setCompare(undefined)
                      }}
                    >
                      <CopyPlus /> Clone
                    </Button>
                    <Button
                      className="ml-auto"
                      size="xs"
                      variant="bar"
                      data-on={pinned === active}
                      disabled={readonly}
                      onClick={() => {
                        setNote(pinned === active ? (pin?.note ?? "") : "")
                        open("pin")
                      }}
                    >
                      <Pin />
                      {pinned === active ? "Pinned" : "Pin"}
                    </Button>
                  </div>
                  <div className="flex gap-2 overflow-x-auto">
                    {packs.map((p, i) => (
                      <div
                        key={i}
                        className={`relative flex min-w-24 flex-1 items-center gap-2 rounded-md border p-1.5 ${i === active ? "border-link bg-link/5" : "border-border-raised bg-well"}`}
                      >
                        <div className="h-10 min-w-0 flex-1">
                          <Plan small pack={p} blue={blue} />
                        </div>
                        <div className="min-w-0">
                          <div className="flex items-center gap-1 type-chrome font-medium">
                            <span className={i === active ? "text-link" : "text-muted-foreground"}>{code(i)}</span>
                            {pinned === i && <Pin className="size-3 text-success" />}
                          </div>
                          {!phone && (
                            <div className="truncate type-label text-muted-foreground">{p.objects[0].title}</div>
                          )}
                        </div>
                        <Button
                          variant="link"
                          aria-pressed={active === i}
                          aria-label={"Choose " + p.objects[0].title + (book.copies?.includes(i) ? " copy " + i : "")}
                          className="absolute inset-0 h-full w-full"
                          disabled={readonly}
                          onClick={() => pick(i)}
                        />
                      </div>
                    ))}
                  </div>
                </div>
              </div>
              {!narrow && inspector && (
                <aside className="w-60 shrink-0 overflow-y-auto border-l border-border bg-card" aria-label="Inspector">
                  {inspection}
                </aside>
              )}
            </div>
            <Dialog
              open={overlay !== undefined}
              onOpenChange={(v) => {
                if (!v && !busy) {
                  setOverlay(undefined)
                  clear()
                }
              }}
            >
              <DialogContent width="md" initialFocus={overlay === "palette" ? search : undefined}>
                <DialogHeader>
                  <DialogTitle>{overlay ? modes[overlay] : "Study"}</DialogTitle>
                  <DialogDescription>
                    {overlay === "review"
                      ? "Destination · JSON download to this device"
                      : overlay === "generate"
                        ? "Local study · No project writes"
                        : "Waterfront · Diner"}
                  </DialogDescription>
                </DialogHeader>
                <DialogBody>
                  {modalBody()}
                  {transient && status}
                </DialogBody>
                {overlay === "review" && (
                  <DialogFooter>
                    <Button onClick={download} disabled={!!busy}>
                      <Download />
                      Export JSON
                    </Button>
                  </DialogFooter>
                )}
                {overlay === "generate" && (
                  <DialogFooter>
                    <Button onClick={generate} disabled={!!busy || !checkedSeed}>
                      <Shuffle />
                      Generate three
                    </Button>
                  </DialogFooter>
                )}
                {overlay === "pin" && (
                  <DialogFooter>
                    {pinned === active && (
                      <Button
                        variant="ghost"
                        onClick={() => {
                          setPin(undefined)
                          setOverlay(undefined)
                        }}
                      >
                        Unpin
                      </Button>
                    )}
                    <Button
                      onClick={() => {
                        setPin({ id: proposal.id, index: active, note: note.trim() })
                        setOverlay(undefined)
                      }}
                    >
                      <Pin />
                      Pin choice
                    </Button>
                  </DialogFooter>
                )}
              </DialogContent>
            </Dialog>
          </div>
        )}
      </WindowScope>
    </div>
  )
}
export default { views: { "gamedesign/main": GameDesign } } satisfies ModuleWeb
