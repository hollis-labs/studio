import { useEffect, useLayoutEffect, useRef, useState } from "react"
import {
  ArrowLeft,
  ArrowRight,
  Braces,
  Check,
  CheckCircle2,
  CircleAlert,
  Copy,
  Download,
  FileText,
  FolderOpen,
  Link2,
  ListChecks,
  LockKeyhole,
  Network,
  PackageCheck,
  Unlink,
} from "lucide-react"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Label } from "@/components/ui/label"
import { Textarea } from "@/components/ui/textarea"
import { SectionLabel } from "@/components/ui/section-label"
import { ViewHeader } from "@/components/ui/view-header"
import { DropZone } from "@/components/ui/drop-zone"
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogBody,
  DialogFooter,
} from "@/components/ui/dialog"
import type { Pack } from "./plan"
import { variantNames } from "./districtModel"
import { parseLinked, type LinkedDraft } from "./linked"
import { download } from "./PlayerHandout"
import {
  buildSelection,
  parseSelection,
  planSelection,
  proofId,
  type Choice,
  type Item,
  type SelectionPack,
} from "./selection"
import { Diagram, SelectionView, catalog, ids } from "./SelectionView"

const steps = [
  { name: "Choose", icon: ListChecks },
  { name: "Links", icon: Network },
  { name: "Review", icon: PackageCheck },
]
const districtRef = (draft: LinkedDraft) =>
  variantNames[draft.district.variant] +
  " · r" +
  draft.district.revision +
  " · " +
  draft.link.districtDigest.slice(0, 8)
const summary = (packet: SelectionPack) => {
  const titles: Record<Item, string> = {
    page: packet.copies.page?.title ?? "",
    map: "Public district geometry" + (packet.mapRevision ? " · r" + packet.mapRevision : ""),
    room: packet.copies.room ? packet.copies.room.objects[0].title + " · r" + packet.copies.room.proposal.revision : "",
    art: packet.copies.art ? packet.copies.art.title + " · " + packet.copies.art.sha256.slice(0, 8) : "",
  }
  return (
    <div className="space-y-3">
      <SectionLabel>Included in this file</SectionLabel>
      {ids
        .filter((key) => !!packet.copies[key])
        .map((key) => {
          const Icon = catalog[key].icon
          return (
            <div key={key} className="flex items-start gap-2">
              <Icon className="mt-0.5 size-4 shrink-0 text-primary" />
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex flex-wrap items-center justify-between gap-1 type-body font-medium">
                  <span>{catalog[key].title}</span>
                  <span className="type-label text-muted-foreground">{key === "art" ? "Reference" : "Copy"}</span>
                </div>
                <p className="break-words type-chrome text-muted-foreground">{titles[key]}</p>
                {key === "page" && (
                  <p className="max-h-28 overflow-auto whitespace-pre-wrap break-words type-chrome">
                    {packet.copies.page?.description}
                  </p>
                )}
                {packet.links
                  .filter((link) => link.from === key)
                  .map((link) => (
                    <p key={link.to} className="flex items-center gap-1 type-label text-link">
                      <Link2 className="size-3.5" />
                      {link.via === "reuse" ? "Existing" : "Copied"} {catalog[link.to].title.toLowerCase()} r
                      {link.revision} · {link.id.replace(/^diner-/, "").slice(0, 8)}
                    </p>
                  ))}
              </div>
            </div>
          )
        })}
      {packet.copies.art && (
        <p className="type-label text-muted-foreground">
          Artwork resolves from the local kit. The file contains its fingerprint, without image bytes.
        </p>
      )}
      {packet.links.some((l) => l.via === "reuse") && (
        <p className="type-chrome text-link">
          Keep the matching linked author file. You’ll need its district to open this selection.
        </p>
      )}
    </div>
  )
}
export type SelectionState = { choice: Choice; target?: LinkedDraft }
type Props = {
  source: LinkedDraft
  baseline?: LinkedDraft
  previous?: SelectionState
  width: number
  validateRoom: (input: unknown) => Promise<Pack>
  onClose: (state: SelectionState) => void
}
type DialogMode = "open" | "target"
type Opened = { packet: SelectionPack; target?: LinkedDraft }
export function SelectiveExport({ source, baseline, previous, width, validateRoom, onClose }: Props) {
  const [choice, setChoice] = useState<Choice>(
    () =>
      previous?.choice ?? {
        picked: source.room.proposal.id === proofId ? ["page", "room", "art"] : ["page", "room"],
        linked: true,
        reuse: false,
        art: "Sea glass",
        message: "",
      },
  )
  const [target, setTarget] = useState(previous?.target ?? baseline)
  const [step, setStep] = useState(0)
  const [focus, setFocus] = useState<Item>(choice.picked.includes("art") ? "art" : "room")
  const [error, setError] = useState("")
  const [status, setStatus] = useState("")
  const [busy, setBusy] = useState(false)
  const [raw, setRaw] = useState(false)
  const [mode, setMode] = useState<DialogMode>()
  const [input, setInput] = useState<string>()
  const [fileTarget, setFileTarget] = useState<LinkedDraft>()
  const [loaded, setLoaded] = useState<Opened>()
  const [opened, setOpened] = useState<Opened>()
  const [review, setReview] = useState<{ choice: Choice; target?: LinkedDraft; packet: SelectionPack }>()
  const heading = useRef<HTMLHeadingElement>(null)
  const body = useRef<HTMLDivElement>(null)
  const scroll = useRef<HTMLDivElement>(null)
  const narrow = width < 890
  const plan = planSelection(source, choice, target)
  const selected = (key: Item) => plan.items.includes(key)
  const candidate =
    opened?.packet ?? (step === 2 && review?.choice === choice && review.target === target ? review.packet : undefined)
  // The message is outside the copy list. Keep that list steady while its
  // new digest is computed, but never enable download for a previous digest.
  const shown =
    candidate ??
    (review?.target === target &&
    review?.choice.picked === choice.picked &&
    review?.choice.linked === choice.linked &&
    review?.choice.reuse === choice.reuse &&
    review?.choice.art === choice.art
      ? review.packet
      : undefined)
  const count = plan.items.length
  const details: Record<Item, string> = {
    page: source.place.title,
    map: districtRef(source),
    room:
      source.room.objects[0].title +
      " · r" +
      source.room.proposal.revision +
      " · " +
      source.room.objects[0].payload.items.length +
      " furnishings",
    art: plan.hasProof
      ? choice.art + " · Exact fit for r" + source.room.proposal.revision
      : "No artwork for this room revision",
  }
  function clear() {
    setRaw(false)
    setError("")
    setStatus("")
  }
  function go(next: number) {
    clear()
    setStep(next)
  }
  function update(delta: Partial<Choice>) {
    clear()
    setChoice((c) => ({ ...c, ...delta }))
  }
  function selectItems(items: Item[], linked = true) {
    update({ picked: items, reuse: false, linked })
    setFocus(items.includes("art") ? "art" : items[0])
  }
  function toggle(key: Item) {
    const picked = selected(key) ? choice.picked.filter((k) => k !== key) : [...choice.picked, key]
    update({
      picked,
      ...(key === "page" || key === "map" ? { reuse: false } : {}),
      ...(key === "page" ? { linked: true } : {}),
    })
    if (picked.includes(key)) setFocus(key)
  }
  function back() {
    if (busy) return
    if (opened) {
      clear()
      setOpened(undefined)
      return
    }
    onClose({ choice, target })
  }
  function open(next: DialogMode) {
    clear()
    setLoaded(undefined)
    setInput(undefined)
    setFileTarget(target)
    setMode(next)
  }
  function applyTarget(match: LinkedDraft) {
    setTarget(match)
    update({ reuse: false })
    setMode(undefined)
    setStep(1)
  }
  function errorMessage(e: unknown) {
    return e instanceof Error ? e.message : "Unable to validate this selection."
  }
  async function task(run: () => Promise<void>) {
    if (busy) return
    setBusy(true)
    setError("")
    setStatus("")
    try {
      await run()
    } catch (e) {
      setError(errorMessage(e))
    } finally {
      setBusy(false)
    }
  }
  async function loadFiles(files: File[], isTarget: boolean) {
    await task(async () => {
      setLoaded(undefined)
      if (!isTarget) setInput(undefined)
      else setFileTarget(undefined)
      if (files.length !== 1 || files[0].size > 256 * 1024) throw Error("Choose one JSON file up to 256 KiB.")
      const value = new TextDecoder("utf-8", { fatal: true }).decode(await files[0].arrayBuffer())
      if (isTarget) {
        setFileTarget(await parseLinked(value, validateRoom))
        return
      }
      setInput(value)
      setLoaded({ packet: await parseSelection(value, validateRoom, fileTarget), target: fileTarget })
    })
  }
  useLayoutEffect(() => {
    body.current?.scrollTo(0, 0)
    const viewport = scroll.current
    if (viewport) viewport.scrollTop = opened || !step ? 0 : (viewport.firstElementChild?.clientHeight ?? 0)
    heading.current?.focus({ preventScroll: true })
  }, [step, opened])
  // A proposal generated for an old selection, note or destination never
  // becomes the reviewable copy, even when its computation finishes later.
  useEffect(() => {
    if (step !== 2 || plan.blocked || opened) return
    let current = true
    buildSelection(source, choice, target)
      .then((packet) => {
        if (current) setReview({ choice, target, packet })
      })
      .catch((e) => {
        if (current) setError(errorMessage(e))
      })
    return () => {
      current = false
    }
  }, [step, source, choice, target, plan.blocked, opened])
  async function exportFile() {
    if (!candidate || opened || plan.blocked) return
    await task(async () => {
      const checked = await parseSelection(JSON.stringify(candidate), validateRoom, target)
      if (checked.id !== candidate.id) throw Error("The selection changed. Review its links again.")
      download("waterfront-selection-" + checked.id.slice(-10) + ".json", JSON.stringify(checked, null, 2) + "\n")
      setStatus("Download requested. Your source drafts and linked district are unchanged.")
    })
  }
  const linkToggle = selected("page") && (
    <Label>
      <Checkbox
        aria-label="Link page to map and room"
        checked={choice.linked}
        onCheckedChange={() => update({ linked: !choice.linked, reuse: false })}
      />
      Link page to map and room
    </Label>
  )
  const choose = (
    <div className="space-y-3">
      <div className="flex flex-wrap gap-1">
        {plan.hasProof && (
          <Button size="sm" variant="bar" onClick={() => selectItems(ids)}>
            <Check />
            All four
          </Button>
        )}
        <Button size="sm" variant="bar" onClick={() => selectItems(plan.hasProof ? ["room", "art"] : ["room"])}>
          {plan.hasProof ? "Room + art" : "Room only"}
        </Button>
        <Button size="sm" variant="bar" onClick={() => selectItems(["page"], false)}>
          <FileText />
          Text only
        </Button>
      </div>
      <div className="divide-y divide-border">
        {ids.map((key) => {
          const Icon = catalog[key].icon
          const missing = (key === "map" && plan.missingMap) || (key === "room" && plan.missingRoom)
          const reuse = key === "map" && plan.reuse
          return (
            <div className="py-3" key={key}>
              <Label>
                <Checkbox
                  checked={selected(key)}
                  aria-label={catalog[key].title}
                  disabled={key === "art" && !plan.hasProof && !selected(key)}
                  onCheckedChange={() => toggle(key)}
                />
                <Icon
                  className={selected(key) ? "size-4 shrink-0 text-primary" : "size-4 shrink-0 text-muted-foreground"}
                />
                <span className="min-w-0 flex-1">
                  <span className="block type-body font-medium">{catalog[key].title}</span>
                  <span className="block truncate type-label text-muted-foreground">{details[key]}</span>
                </span>
                <span
                  className={
                    missing
                      ? "type-label text-attention"
                      : reuse
                        ? "type-label text-link"
                        : "type-label text-muted-foreground"
                  }
                >
                  {missing
                    ? "Needed"
                    : reuse
                      ? "Reuse"
                      : !selected(key)
                        ? "Skip"
                        : key === "page" && !plan.linked
                          ? "Text only"
                          : key === "art"
                            ? "Reference"
                            : "Copy"}
                </span>
              </Label>
              {key === "art" && selected("art") && plan.hasProof && (
                <div className="mt-2 flex flex-wrap gap-1 pl-6">
                  {(["Sea glass", "Rose"] as const).map((art) => (
                    <Button
                      size="sm"
                      variant="bar"
                      aria-pressed={choice.art === art}
                      data-on={choice.art === art}
                      key={art}
                      onClick={() => {
                        update({ art })
                        setFocus("art")
                      }}
                    >
                      {art}
                    </Button>
                  ))}
                </div>
              )}
            </div>
          )
        })}
      </div>
    </div>
  )
  const links = (
    <div className="space-y-4">
      {plan.missingMap && (
        <div className="space-y-2">
          <p className="flex items-center gap-2 type-body font-medium">
            <CircleAlert className="size-4 text-attention" />
            The page needs {variantNames[source.district.variant]} r{source.district.revision}
          </p>
          <p className="type-chrome text-muted-foreground">
            {plan.canReuse
              ? "The saved district matches. Reference that exact file or copy its public geometry."
              : target
                ? "Different district or changed geometry. The saved entrance may no longer match."
                : "Choose a matching linked author file or copy this district."}
          </p>
          <div className="flex flex-wrap gap-2">
            {plan.canReuse && (
              <Button size="sm" onClick={() => update({ reuse: true })}>
                <Link2 />
                Use existing r{source.district.revision}
              </Button>
            )}
            <Button size="sm" variant={plan.canReuse ? "outline" : "default"} onClick={() => toggle("map")}>
              <Copy />
              Copy district
            </Button>
          </div>
        </div>
      )}
      {plan.missingRoom && (
        <div className="space-y-2">
          <p className="flex items-center gap-2 type-body font-medium">
            <CircleAlert className="size-4 text-attention" />
            Interior r{source.room.proposal.revision} is missing
          </p>
          <p className="type-chrome text-muted-foreground">
            {plan.linked && selected("art")
              ? "One interior copy serves both the Place page and its artwork."
              : selected("art")
                ? "The artwork needs this exact floor plan."
                : "The page needs an interior, or it can travel as text alone."}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" onClick={() => toggle("room")}>
              Add interior
            </Button>
            {selected("art") && (
              <Button size="sm" variant="outline" onClick={() => toggle("art")}>
                Skip artwork
              </Button>
            )}
          </div>
        </div>
      )}
      {selected("art") && !plan.hasProof && (
        <Button size="sm" variant="outline" onClick={() => toggle("art")}>
          Skip artwork
        </Button>
      )}
      {!!count && !plan.blocked && (
        <div className="space-y-2">
          <p className="flex items-center gap-2 type-body font-medium">
            <CheckCircle2 className="size-4 text-primary" />
            {plan.linked || selected("art") ? "All links resolved" : "No dependencies"}
          </p>
          {plan.linked && (
            <p className="type-chrome">
              The page opens {plan.reuse ? "the matching district" : "a public district copy"} and the copied interior.
            </p>
          )}
          {selected("art") && (
            <p className="type-chrome">{choice.art} matches this interior. Its local reference is included.</p>
          )}
          {!plan.linked && selected("page") && (
            <p className="type-chrome">Only the page’s public title and description travel.</p>
          )}
        </div>
      )}
      {linkToggle}
      {plan.linked && (plan.missingMap || plan.missingRoom) && (
        <Button size="sm" variant="bar" onClick={() => update({ linked: false, reuse: false })}>
          <Unlink />
          Unlink page
        </Button>
      )}
      {plan.linked && !selected("map") && (
        <div className="space-y-2 border-t border-border pt-3">
          <SectionLabel>Reuse target</SectionLabel>
          <p className="type-chrome text-muted-foreground">
            {target ? districtRef(target) : "No linked file selected"}
          </p>
          <div className="flex flex-wrap gap-2">
            <Button size="sm" variant="outline" onClick={() => open("target")}>
              <FolderOpen />
              Choose target
            </Button>
            {plan.reuse && (
              <Button size="sm" variant="bar" onClick={() => toggle("map")}>
                Copy instead
              </Button>
            )}
          </div>
        </div>
      )}
    </div>
  )
  const inspection = (
    <div className="space-y-4">
      {shown ? (
        <>
          {summary(shown)}
          {opened && shown.message && (
            <div className="space-y-1">
              <SectionLabel>Message</SectionLabel>
              <p className="whitespace-pre-wrap break-words type-body">{shown.message}</p>
            </div>
          )}
        </>
      ) : (
        !error && (
          <p role="status" className="type-chrome">
            Preparing review…
          </p>
        )
      )}
      {!opened && (
        <label className="block space-y-1 type-chrome">
          <span>Message with export · Optional</span>
          <Textarea
            aria-label="Message with export"
            placeholder="Add context for the recipient…"
            rows={2}
            maxLength={2000}
            value={choice.message}
            disabled={busy}
            onChange={(e) => update({ message: e.target.value })}
          />
        </label>
      )}
      <p className="flex items-start gap-2 type-label text-muted-foreground">
        <LockKeyhole className="size-4 shrink-0" />
        Author file. Private hook and briefing location excluded. Review public text, message and room history before
        sharing.
      </p>
      {candidate && (
        <div className="space-y-2">
          <div className="flex flex-wrap gap-1">
            <Button variant="bar" size="sm" aria-expanded={raw} onClick={() => setRaw(!raw)}>
              <Braces />
              {raw ? "Hide JSON" : "Inspect JSON"}
            </Button>
            {!opened && plan.reuse && (
              <Button variant="bar" size="sm" disabled={busy} onClick={() => open("target")}>
                Change target
              </Button>
            )}
            {opened && candidate.copies.room && (
              <Button
                variant="bar"
                size="sm"
                onClick={() => download("diner-room.json", JSON.stringify(candidate.copies.room, null, 2) + "\n")}
              >
                Extract room
              </Button>
            )}
          </div>
          {raw && (
            <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-lg border border-border bg-well p-2 type-label">
              {JSON.stringify(candidate, null, 2)}
            </pre>
          )}
        </div>
      )}
    </div>
  )
  return (
    <section
      className="flex min-h-0 flex-1 flex-col"
      aria-label="Selective export"
      onKeyDown={(e) => {
        if (e.key === "Escape" && !e.defaultPrevented && !mode) {
          e.preventDefault()
          e.stopPropagation()
          if (!e.repeat) back()
        }
      }}
    >
      <ViewHeader
        compact
        title={opened ? "Selection preview" : "Selective export"}
        icon={<Network />}
        summary={narrow ? undefined : opened ? "Validated · Read only" : source.place.title}
      >
        <Button variant="bar" size="sm" disabled={busy} onClick={back}>
          <ArrowLeft />
          {opened ? "Back to selection" : "Place"}
        </Button>
        <Button size="sm" variant="bar" disabled={busy} onClick={() => open("open")}>
          <FolderOpen />
          Reopen selection
        </Button>
      </ViewHeader>
      <div ref={scroll} className={narrow ? "min-h-0 flex-1 overflow-y-auto" : "flex min-h-0 flex-1"}>
        <SelectionView
          source={source}
          target={opened ? opened.target : target}
          choice={choice}
          packet={candidate}
          plan={plan}
          focus={focus}
          setFocus={setFocus}
          narrow={narrow}
        />
        <aside
          className={
            narrow
              ? "border-t border-border bg-card"
              : "flex w-[27rem] shrink-0 flex-col border-l border-border bg-card"
          }
        >
          {!opened && (
            <div className="sticky top-0 z-10 flex flex-wrap items-center gap-1 border-b border-border bg-card p-2">
              {steps.map(({ name, icon: Icon }, i) => (
                <Button
                  size="sm"
                  variant="bar"
                  disabled={busy}
                  key={name}
                  data-on={step === i}
                  aria-pressed={step === i}
                  onClick={() => go(i)}
                >
                  <Icon />
                  {name}
                </Button>
              ))}
            </div>
          )}
          <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4" ref={body}>
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="type-title font-semibold" ref={heading} tabIndex={-1}>
                {opened
                  ? "Reopened copy"
                  : step === 0
                    ? "Choose contents"
                    : step === 1
                      ? "Check dependencies"
                      : plan.blocked
                        ? "Review paused"
                        : "Review export"}
              </h2>
              <span
                role="status"
                className={
                  plan.blocked && !opened ? "ml-auto type-label text-attention" : "ml-auto type-label text-primary"
                }
              >
                {opened ? "Validated" : plan.blocked || "Ready"}
              </span>
            </div>
            {!opened && (step !== 2 || plan.blocked) && <Diagram p={plan} />}
            {opened ? (
              inspection
            ) : step === 0 ? (
              choose
            ) : step === 1 ? (
              links
            ) : plan.blocked ? (
              <Button variant="outline" onClick={() => go(count ? 1 : 0)}>
                {count ? "Resolve links" : "Choose contents"}
              </Button>
            ) : (
              inspection
            )}
          </div>
          <div className="sticky bottom-0 z-10 space-y-2 border-t border-border bg-card p-3">
            {error && !mode && (
              <p className="type-chrome text-destructive" role="alert">
                {error}
              </p>
            )}
            {status && (
              <p className="type-chrome text-primary" role="status">
                {status}
              </p>
            )}
            <p className="type-label text-muted-foreground">
              {opened
                ? "Read only · No editor drafts replaced"
                : count + " selected" + (plan.reuse ? " · 1 reused" : "") + " · Local JSON · No replacements"}
            </p>
            <div className="flex flex-wrap items-center justify-between gap-2">
              {opened ? (
                <Button variant="outline" onClick={back}>
                  Return to selection
                </Button>
              ) : (
                <>
                  <Button variant="outline" disabled={busy} onClick={() => go(step === 0 ? 2 : 0)}>
                    {step === 0 ? "Preview" : "Selection"}
                  </Button>
                  {step === 2 ? (
                    <Button disabled={busy || !!plan.blocked || !candidate} onClick={() => void exportFile()}>
                      <Download />
                      {busy ? "Checking…" : "Export selection"}
                    </Button>
                  ) : (
                    <Button disabled={!count || (step === 1 && !!plan.blocked)} onClick={() => go(step + 1)}>
                      {step === 0 ? "Check links" : "Review export"}
                      <ArrowRight />
                    </Button>
                  )}
                </>
              )}
            </div>
          </div>
        </aside>
      </div>
      {mode && (
        <Dialog
          open
          onOpenChange={(v) => {
            if (!v && !busy) {
              setMode(undefined)
              setError("")
            }
          }}
        >
          <DialogContent width="md">
            <DialogHeader>
              <DialogTitle>{mode === "open" ? "Reopen selection" : "Choose reuse target"}</DialogTitle>
              <DialogDescription>
                {mode === "open"
                  ? "Validate a local selection and open it read only. Your edits stay in place."
                  : "Use a linked author file to check the district. Changing targets clears your reuse decision."}
              </DialogDescription>
            </DialogHeader>
            <DialogBody>
              <div className="space-y-3">
                {mode === "open" && (
                  <DropZone
                    state={busy ? "busy" : "idle"}
                    label="Selection JSON"
                    description="Choose an exported selection."
                    onFiles={(files) => void loadFiles(files, false)}
                  />
                )}
                {error && (
                  <p className="type-chrome text-destructive" role="alert">
                    {error}
                  </p>
                )}
                {mode === "open" && loaded ? (
                  <p className="type-chrome">
                    Validated ·{" "}
                    {ids
                      .filter((k) => !!loaded.packet.copies[k])
                      .map((k) => catalog[k].title)
                      .join(" · ")}
                  </p>
                ) : (
                  (mode === "target" || input) && (
                    <>
                      <SectionLabel>District reference</SectionLabel>
                      <p className="type-chrome">{fileTarget ? districtRef(fileTarget) : "No linked target"}</p>
                      <DropZone
                        state={busy ? "busy" : "idle"}
                        label="Linked author JSON"
                        description="Use a matching linked author file."
                        onFiles={(files) => void loadFiles(files, true)}
                      />
                      {baseline && (
                        <Button
                          variant="bar"
                          size="sm"
                          onClick={() => {
                            setError("")
                            setFileTarget(baseline)
                          }}
                          disabled={busy}
                        >
                          Use saved snapshot
                        </Button>
                      )}
                    </>
                  )
                )}
              </div>
            </DialogBody>
            <DialogFooter>
              <Button
                variant="outline"
                disabled={busy}
                onClick={() => {
                  setMode(undefined)
                  setError("")
                }}
              >
                Cancel
              </Button>
              {mode === "target" ? (
                <Button
                  disabled={!fileTarget || busy}
                  onClick={() => {
                    if (fileTarget) applyTarget(fileTarget)
                  }}
                >
                  Use target
                </Button>
              ) : loaded ? (
                <Button
                  disabled={busy}
                  onClick={() => {
                    setOpened(loaded)
                    setMode(undefined)
                    clear()
                    setFocus(loaded.packet.copies.art ? "art" : "page")
                  }}
                >
                  Open selection
                </Button>
              ) : (
                <Button
                  disabled={!input || busy}
                  onClick={() =>
                    void task(async () =>
                      setLoaded({ packet: await parseSelection(input, validateRoom, fileTarget), target: fileTarget }),
                    )
                  }
                >
                  Retry validation
                </Button>
              )}
            </DialogFooter>
          </DialogContent>
        </Dialog>
      )}
    </section>
  )
}
