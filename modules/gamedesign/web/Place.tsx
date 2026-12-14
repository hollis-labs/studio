import { useEffect, useLayoutEffect, useRef, useState } from "react"
import {
  ArrowLeft,
  BookOpen,
  Check,
  Coffee,
  Download,
  Eye,
  FolderOpen,
  Link2,
  LockKeyhole,
  Map,
  Minus,
  Network,
  Plus,
  Save,
  Scan,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import { IconButton } from "@/components/ui/icon-button"
import { DropZone } from "@/components/ui/drop-zone"
import { Input } from "@/components/ui/input"
import { SectionLabel } from "@/components/ui/section-label"
import { Textarea } from "@/components/ui/textarea"
import { ViewHeader } from "@/components/ui/view-header"
import {
  Dialog,
  DialogBody,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogContent,
  DialogFooter,
} from "@/components/ui/dialog"
import { DistrictMap } from "./DistrictMap"
import { variantNames, type District } from "./districtModel"
import { home, Plan, type Pack } from "./plan"
import { linkDraft, parseLinked, projectPlayer, type LinkedDraft, type PlacePage, type PlayerPack } from "./linked"
import { PlayerHandout, download } from "./PlayerHandout"

import { SelectiveExport, type SelectionState } from "./SelectiveExport"
export type Binding = LinkedDraft
type Props = {
  district: District
  active: Pack
  saved?: Binding
  width: number
  validateRoom: (data: unknown) => Promise<Pack>
  onDirty: (value: boolean) => void
  onSave: (draft: Binding) => void
  onOpen: (draft: LinkedDraft) => void
  onClose: () => void
}
const defaultPage = (room: Pack): PlacePage => ({
  title: room.objects[0].title,
  description:
    "The night diner stays open until the first ferry. From the landing, follow the lights along the waterfront and look for the south door.",
  privateHook: "",
})
export const roomLabel = (room: Pack) => room.objects[0].title + " · r" + room.proposal.revision
const versionLabel = (room: Pack) => roomLabel(room) + " · " + room.proposal.id.slice(6, 14)
type Mode = "open" | "review" | "discard"

export function Place({ district, active, saved, width, validateRoom, onDirty, onSave, onOpen, onClose }: Props) {
  const [original] = useState(() => saved?.place ?? defaultPage(active))
  const [page, setPage] = useState(original)
  const [room, setRoom] = useState(saved?.room ?? active)
  const [mode, setMode] = useState<Mode>()
  const [inside, setInside] = useState(false)
  const [outsideCamera, panOutside] = useState(home),
    [insideCamera, panInside] = useState(home)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const [checked, setChecked] = useState<LinkedDraft>()
  const [selection, setSelection] = useState<LinkedDraft>()
  const [previous, setPrevious] = useState<SelectionState>()
  const selectionButton = useRef<HTMLButtonElement>(null)
  const priorSelection = useRef(false)
  const [player, setPlayer] = useState<PlayerPack>()
  const [status, setStatus] = useState("")
  const back = useRef<HTMLButtonElement>(null)
  const playerButton = useRef<HTMLButtonElement>(null)
  const priorView = useRef(false)
  const camera = inside ? insideCamera : outsideCamera
  const pan = inside ? panInside : panOutside
  const zoom = (scale: number) => pan({ ...camera, zoom: Math.max(0.6, Math.min(4, camera.zoom * scale)) })
  const narrow = width < 825,
    phone = width < 620
  const districtName = variantNames[district.variant]
  const changed =
    JSON.stringify(page) !== JSON.stringify(saved?.place ?? original) ||
    room.proposal.id !== (saved?.room ?? active).proposal.id
  const prepared = !!saved && !changed
  const different = !!saved && saved.room.proposal.id !== active.proposal.id
  useEffect(() => {
    onDirty(changed)
    return () => onDirty(false)
  }, [onDirty, changed])
  useLayoutEffect(() => {
    if (!player && !selection)
      (priorSelection.current ? selectionButton : priorView.current ? playerButton : back).current?.focus({
        preventScroll: true,
      })
    priorSelection.current = !!selection
    priorView.current = !!player
  }, [player, selection])
  function clear() {
    setStatus("")
    setError("")
    setChecked(undefined)
  }
  function close() {
    if (busy) return
    clear()
    if (changed) setMode("discard")
    else onClose()
  }
  function change(delta: Partial<PlacePage>) {
    clear()
    setPage({ ...page, ...delta })
  }
  async function run(operation: () => Promise<void>) {
    if (busy) return
    setBusy(true)
    setError("")
    setStatus("")
    try {
      await operation()
    } catch (e) {
      setError(e instanceof Error ? e.message : "Unable to validate the link.")
    } finally {
      setBusy(false)
    }
  }
  async function prepare(action: "save" | "review" | "player" | "selection") {
    await run(async () => {
      const linked = await linkDraft(district, room, page)
      const verified = await parseLinked(linked, validateRoom)
      if (action === "save") {
        onSave(verified)
        setStatus("Saved in this window. Export a linked draft to keep it.")
      } else if (action === "selection") setSelection(verified)
      else if (action === "player") setPlayer(projectPlayer(verified))
      else {
        setChecked(verified)
        setMode("review")
      }
    })
  }
  async function read(files: File[]) {
    await run(async () => {
      setChecked(undefined)
      if (files.length !== 1 || files[0].size > 256 * 1024) throw Error("Choose one linked JSON draft up to 256 KiB.")
      const raw = new TextDecoder("utf-8", { fatal: true }).decode(await files[0].arrayBuffer())
      setChecked(await parseLinked(raw, validateRoom))
    })
  }
  async function exportCopy() {
    if (!checked) return
    await run(async () => {
      const outgoing = await parseLinked(checked, validateRoom)
      download("waterfront-linked-" + outgoing.link.id.slice(5, 13) + ".json", JSON.stringify(outgoing, null, 2) + "\n")
      setMode(undefined)
      setChecked(undefined)
      setStatus("Downloaded the linked author copy.")
    })
  }
  // The public component gets an allowlisted projection only. No author fields or
  // full map are mounted underneath it or serialized into either public download.
  if (selection)
    return (
      <SelectiveExport
        source={selection}
        baseline={saved}
        previous={previous}
        validateRoom={validateRoom}
        width={width}
        onClose={(state) => {
          setPrevious(state)
          setSelection(undefined)
        }}
      />
    )
  if (player) return <PlayerHandout player={player} onBack={() => setPlayer(undefined)} />
  const opening = mode === "open"
  return (
    <section
      className="flex min-h-0 flex-1 flex-col"
      aria-label="Place editor"
      onKeyDown={(e) => {
        if (e.key === "Escape" && !mode && !e.defaultPrevented) {
          e.preventDefault()
          e.stopPropagation()
          if (!e.repeat) close()
        }
      }}
    >
      <ViewHeader
        compact
        title="Place"
        icon={<BookOpen />}
        summary={phone ? undefined : prepared ? "Linked · Author view" : "Author draft"}
      >
        <Button ref={back} size="sm" variant="bar" disabled={busy} onClick={close}>
          <ArrowLeft />
          Back
        </Button>
        <Button
          size="sm"
          variant="bar"
          disabled={busy || changed}
          onClick={() => {
            clear()
            setMode("open")
          }}
        >
          <FolderOpen />
          Reopen linked draft
        </Button>
        <Button ref={selectionButton} size="sm" variant="bar" disabled={busy} onClick={() => void prepare("selection")}>
          <Network />
          Selective export
        </Button>
        <Button ref={playerButton} size="sm" variant="bar" disabled={busy} onClick={() => void prepare("player")}>
          <Eye />
          Player view
        </Button>
        <Button
          size="sm"
          variant={prepared ? "default" : "outline"}
          disabled={busy || !prepared}
          onClick={() => void prepare("review")}
        >
          <Download />
          Review link
        </Button>
      </ViewHeader>
      <div className={narrow ? "min-h-0 flex-1 overflow-y-auto" : "flex min-h-0 flex-1"}>
        <div className={narrow ? "flex h-80 min-w-0 flex-col bg-desk" : "flex min-w-0 flex-1 flex-col bg-desk"}>
          <div className="flex flex-wrap items-center gap-1 border-b border-border bg-card px-2 py-1.5">
            <Button variant="bar" size="sm" data-on={!inside} aria-pressed={!inside} onClick={() => setInside(false)}>
              <Map />
              {phone ? "District" : districtName}
            </Button>
            <Button variant="bar" size="sm" data-on={inside} aria-pressed={inside} onClick={() => setInside(true)}>
              <Coffee />
              {phone ? "Diner" : room.objects[0].title}
            </Button>
            <div className="ml-auto flex items-center gap-1">
              <IconButton label="Zoom out" icon={<Minus />} disabled={camera.zoom <= 0.6} onClick={() => zoom(0.8)} />
              {!phone && <span className="type-label text-muted-foreground">{Math.round(camera.zoom * 100)}%</span>}
              <IconButton label="Zoom in" icon={<Plus />} disabled={camera.zoom >= 4} onClick={() => zoom(1.25)} />
              <IconButton label="Fit plan" icon={<Scan />} onClick={() => pan(home)} />
            </div>
          </div>
          <div className="min-h-0 flex-1 overflow-hidden">
            {inside ? (
              <Plan
                pack={room}
                onExit={() => setInside(false)}
                camera={insideCamera}
                onCamera={panInside}
                access={false}
              />
            ) : (
              <DistrictMap
                district={district}
                selected="diner"
                touring
                camera={outsideCamera}
                onCamera={panOutside}
                onEnter={() => setInside(true)}
              />
            )}
          </div>
          <div className="flex flex-wrap items-center gap-2 border-t border-border bg-card px-3 py-2 type-chrome">
            <Link2 className="size-4 text-primary" />
            <span>
              {districtName} r{district.revision} → {roomLabel(room)}
            </span>
            <span className="ml-auto type-label text-muted-foreground">
              {inside ? "Exit through the south door" : "Select the diner to enter"}
            </span>
          </div>
        </div>
        <aside
          className={
            narrow ? "border-t border-border bg-card" : "flex w-96 shrink-0 flex-col border-l border-border bg-card"
          }
        >
          <div className="min-h-0 flex-1 divide-y divide-border overflow-y-auto">
            <div className="space-y-3 p-4">
              <SectionLabel trailing={<Eye className="size-4 text-primary" />}>Public page</SectionLabel>
              <label className="block space-y-1 type-chrome">
                <span>Place title</span>
                <Input
                  aria-label="Place title"
                  disabled={busy}
                  value={page.title}
                  maxLength={80}
                  onChange={(e) => change({ title: e.target.value })}
                />
              </label>
              <label className="block space-y-1 type-chrome">
                <span>Public description</span>
                <Textarea
                  aria-label="Public description"
                  disabled={busy}
                  rows={5}
                  maxLength={2000}
                  value={page.description}
                  onChange={(e) => change({ description: e.target.value })}
                />
              </label>
            </div>
            <div className="space-y-2 p-4">
              <SectionLabel trailing={<LockKeyhole className="size-4 text-link" />}>Author only</SectionLabel>
              <label className="block space-y-1 type-chrome">
                <span>Private hook</span>
                <Textarea
                  aria-label="Private hook"
                  disabled={busy}
                  rows={3}
                  maxLength={2000}
                  placeholder="Who is waiting at the corner booth?"
                  value={page.privateHook}
                  onChange={(e) => change({ privateHook: e.target.value })}
                />
              </label>
              <p className="type-label text-muted-foreground">
                The hook and briefing location stay out of player files.
              </p>
            </div>
            <div className="space-y-2 p-4">
              <SectionLabel>Interior link</SectionLabel>
              {different ? (
                <>
                  <p className="type-chrome text-muted-foreground">
                    The open room differs from this place. Choose which revision to keep.
                  </p>
                  {[saved.room, active].map((candidate, i) => (
                    <Button
                      key={candidate.proposal.id}
                      className="w-full justify-start"
                      size="sm"
                      variant="bar"
                      aria-pressed={room.proposal.id === candidate.proposal.id}
                      data-on={room.proposal.id === candidate.proposal.id}
                      disabled={busy}
                      onClick={() => {
                        clear()
                        setRoom(candidate)
                        setInside(true)
                      }}
                    >
                      {room.proposal.id === candidate.proposal.id && <Check />}
                      {i ? "Current" : "Linked"} · {versionLabel(candidate)}
                    </Button>
                  ))}
                </>
              ) : (
                <p className="type-chrome">{versionLabel(room)}</p>
              )}
            </div>
          </div>
          <footer className="space-y-2 border-t border-border p-4">
            {error && (
              <p role="alert" className="type-chrome text-destructive">
                {error}
              </p>
            )}
            <p role="status" className="type-label text-muted-foreground">
              {busy
                ? "Checking district and interior…"
                : status ||
                  (prepared
                    ? "The link follows district edits and keeps this exact interior."
                    : "Save to link this footprint, interior and page in this window.")}
            </p>
            <Button className="w-full" disabled={busy || prepared} onClick={() => void prepare("save")}>
              <Save />
              Save place
            </Button>
          </footer>
        </aside>
      </div>
      {mode && (
        <Dialog
          open
          onOpenChange={(v) => {
            if (!v && !busy) {
              setMode(undefined)
              clear()
            }
          }}
        >
          <DialogContent width="md">
            <DialogHeader>
              <DialogTitle>
                {mode === "discard" ? "Discard page edits?" : opening ? "Reopen linked draft" : "Review linked draft"}
              </DialogTitle>
              <DialogDescription>
                {mode === "discard"
                  ? "The previously saved link will stay intact."
                  : opening
                    ? "Open a detached copy of the district, room and Place page."
                    : "Author copy · JSON download to this device"}
              </DialogDescription>
            </DialogHeader>
            <DialogBody>
              {opening && (
                <DropZone
                  state={busy ? "busy" : "idle"}
                  label="Choose a linked draft"
                  description="One linked author JSON file up to 256 KiB."
                  onFiles={(files) => void read(files)}
                />
              )}
              {checked && (
                <div className="space-y-3 py-2">
                  <div className="flex gap-2">
                    <div className="h-28 min-w-0 flex-1">
                      <DistrictMap district={checked.district} small />
                    </div>
                    <div className="h-28 min-w-0 flex-1">
                      <Plan pack={checked.room} small />
                    </div>
                  </div>
                  <SectionLabel>Included together</SectionLabel>
                  <p className="break-words type-title font-semibold">{checked.place.title}</p>
                  <div className="space-y-1 type-chrome">
                    <p>
                      {variantNames[checked.district.variant]} · r{checked.link.districtRevision} ·{" "}
                      {checked.link.districtDigest.slice(0, 8)}
                    </p>
                    <p>
                      {versionLabel(checked.room)} · {checked.room.objects[0].payload.items.length} furnishings
                    </p>
                    <p>Place page · {checked.link.placeDigest.slice(0, 8)}</p>
                  </div>
                  <p className="flex items-start gap-2 type-chrome text-link">
                    <LockKeyhole className="size-4 shrink-0" />
                    Includes the briefing location{checked.place.privateHook ? " and private hook" : ""}. Use Player
                    view for a public copy.
                  </p>
                  {opening && (
                    <p className="type-label text-muted-foreground">
                      This selects the room and replaces the district copy slot. Existing candidates stay in their
                      trays.
                    </p>
                  )}
                </div>
              )}
              {error && (
                <p role="alert" className="type-chrome text-destructive">
                  {error}
                </p>
              )}
            </DialogBody>
            <DialogFooter>
              <Button
                variant="outline"
                disabled={busy}
                onClick={() => {
                  setMode(undefined)
                  clear()
                }}
              >
                Cancel
              </Button>
              {mode === "discard" ? (
                <Button onClick={onClose}>Discard edits</Button>
              ) : opening ? (
                <Button
                  disabled={busy || !checked}
                  onClick={() => {
                    if (checked) onOpen(checked)
                  }}
                >
                  Open linked copy
                </Button>
              ) : (
                <Button disabled={busy || !checked} onClick={() => void exportCopy()}>
                  <Download />
                  Export linked draft
                </Button>
              )}
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </section>
  )
}
