// The Projects view (projects/main): the projects, what each has cost and made, and the
// related things across the system. A list with search and a tag filter beside a detail pane
// (at a narrow width the detail replaces the list): the description and tags in place, Set as
// current, archive, spend by provider and by tag, the assets grid and the related links as
// cite chips. New projects are made in the same pane.
//
// It reads this module's routes (GET list, GET project/{slug}); spend and what a project's
// calls made come from the media module's ledger through its media.spend command, server side.
// Asset previews are the assets module's file route; a click opens the asset in Assets.
import { CiteRef, CiteText, Icon, type ModuleWeb, useEvent, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { type ReactNode, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { IconButton } from "@/components/ui/icon-button"
import { Identifier } from "@/components/ui/identifier"
import { Input } from "@/components/ui/input"
import { Item, ItemContent, ItemDescription, ItemTitle } from "@/components/ui/item"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { Label } from "@/components/ui/label"
import { MetaLine } from "@/components/ui/meta-line"
import { ScrollArea } from "@/components/ui/scroll-area"
import { SectionLabel } from "@/components/ui/section-label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Separator } from "@/components/ui/separator"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Text } from "@/components/ui/text"
import { Textarea } from "@/components/ui/textarea"
import { ViewHeader } from "@/components/ui/view-header"

// ---- what the routes return ----------------------------------------------------------------

interface Project {
  slug: string
  name: string
  description: string
  tags: string[]
  /** The media Kit's slug ("" for none). */
  kit: string
  status: "active" | "archived"
  created_at: string
  updated_at: string
}

interface Totals {
  today_usd: number
  week_usd: number
  all_usd: number
  calls: number
}

interface Row extends Project {
  current: boolean
  asset_count: number
  link_count: number
  spend: Totals | null
}

interface TagCount {
  tag: string
  projects: number
}

interface List {
  current: string
  projects: Row[]
  tags: TagCount[]
  no_project?: Totals
  spend_note?: string
}

interface Link {
  ref: string
  label: string
  added_by: "owner" | "agent"
  created_at: string
}

interface AssetItem {
  suite: string
  asset_id: string
  made: boolean
  assigned: boolean
  at: string
}

interface Spend extends Totals {
  by_provider: { suite: string; provider: string; calls: number; usd: number }[]
  by_tag: { key: string; calls: number; usd: number }[]
}

/** The project's Kit as the design suite has it now (media.kit_get): shown, never stored. */
interface KitInfo {
  ref: string
  slug: string
  version: number
  title: string
  archived: boolean
  versions: number[]
  identities: { id: string; kind?: string; title?: string }[]
  variants: string[]
  default_variant?: string
  framing: string[]
  voice_cast: { id: string; provider: string; voice: string; model?: string }[]
}

/** A Kit as the design suite lists it (GET kits). */
interface KitEntry {
  slug: string
  version?: number
  title?: string
  archived?: boolean
  error?: string
}

interface Detail extends Project {
  current: boolean
  ref: string
  links: Link[]
  assets: AssetItem[]
  spend: Spend | null
  spend_note?: string
  kit_info?: KitInfo
  kit_note?: string
}

/** The assets module's GET /asset/{suite}/{id}, as far as this page reads it. */
interface Asset {
  kind: string
  format: string
  prompt: string
  width?: number
  height?: number
}

const ALL = "_all"
const NARROW = 720
const enc = encodeURIComponent
const message = (e: unknown) => (e instanceof Error ? e.message : String(e))

function money(v: number): string {
  if (v > 0 && v < 0.01) return `$${v.toFixed(4)}`
  return `$${v.toFixed(2)}`
}

/** A tag as the server makes one: lower case letters and digits, dashes between. */
function tagOf(s: string): string {
  return s
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 40)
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

/** A reference as a chip: studio.project:<slug> by its kind (the page's detector does not know it), anything else as written. */
function RefChip({ refText }: { refText: string }) {
  if (refText.startsWith("studio.project:")) {
    return <CiteRef refId={{ kind: "studio.project", canonical: refText.slice("studio.project:".length) }} raw={refText} />
  }
  return <CiteText text={refText} />
}

// ---- tags --------------------------------------------------------------------------------

/** Tags as removable badges, a field to add one, and the known tags as suggestions. */
function TagEditor({ tags, known, onChange, busy }: { tags: string[]; known: string[]; onChange: (tags: string[]) => void; busy?: boolean }) {
  const [draft, setDraft] = useState("")
  const add = (raw: string) => {
    const next = [...tags]
    for (const part of raw.split(",")) {
      const t = tagOf(part)
      if (t && !next.includes(t)) next.push(t)
    }
    setDraft("")
    if (next.length !== tags.length) onChange(next)
  }
  const q = tagOf(draft)
  const suggestions = known.filter((t) => !tags.includes(t) && (q === "" || t.includes(q))).slice(0, 8)
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex flex-wrap items-center gap-1.5">
        {tags.length === 0 && (
          <Text variant="meta" tone="muted">
            No tags.
          </Text>
        )}
        {tags.map((t) => (
          <Badge key={t} variant="outline" className="gap-0.5 pr-0.5">
            {t}
            <IconButton label={`Remove ${t}`} icon={<Icon name="x" />} size="icon-xs" disabled={busy} onClick={() => onChange(tags.filter((x) => x !== t))} />
          </Badge>
        ))}
      </div>
      <Input
        controlSize="xs"
        value={draft}
        onChange={(e) => setDraft(e.target.value)}
        onKeyDown={(e) => {
          if ((e.key === "Enter" || e.key === ",") && draft.trim()) {
            e.preventDefault()
            add(draft)
          }
        }}
        onBlur={() => draft.trim() && add(draft)}
        placeholder="Add a tag: sandbox, game-dev, the-city"
        aria-label="Add a tag"
        disabled={busy}
        className="max-w-72"
      />
      {suggestions.length > 0 && (
        <div className="flex flex-wrap items-center gap-1">
          {suggestions.map((t) => (
            <Button key={t} size="xs" variant="ghost" disabled={busy} onClick={() => add(t)}>
              <Icon name="plus" />
              {t}
            </Button>
          ))}
        </div>
      )}
    </div>
  )
}

// ---- the list ----------------------------------------------------------------------------

function ProjectRow({ p, selected, onSelect }: { p: Row; selected: boolean; onSelect: () => void }) {
  return (
    <Item as="button" size="dense" selected={selected} onClick={onSelect} title={p.description || p.name}>
      <ItemContent className="min-w-0">
        <ItemTitle className="w-full min-w-0">
          <span className="min-w-0 flex-1 truncate">{p.name}</span>
          {p.current && (
            <Badge size="xs" tone="info" dot>
              current
            </Badge>
          )}
          {p.status === "archived" && (
            <Badge size="xs" tone="neutral">
              archived
            </Badge>
          )}
          {p.spend && <span className="shrink-0 tabular-nums">{money(p.spend.all_usd)}</span>}
        </ItemTitle>
        <ItemDescription className="flex w-full min-w-0 flex-wrap items-center gap-1">
          {p.tags.map((t) => (
            <Badge key={t} size="xs" variant="outline">
              {t}
            </Badge>
          ))}
          <span className="min-w-0 flex-1 truncate">
            {[
              p.spend ? `today ${money(p.spend.today_usd)} · 7 days ${money(p.spend.week_usd)}` : "",
              `${p.asset_count} ${p.asset_count === 1 ? "asset" : "assets"}`,
            ]
              .filter(Boolean)
              .join(" · ")}
          </span>
        </ItemDescription>
      </ItemContent>
    </Item>
  )
}

// ---- the new project form ----------------------------------------------------------------

function NewProject({
  known,
  narrow,
  onCancel,
  onMade,
  api,
}: {
  known: string[]
  narrow: boolean
  onCancel: () => void
  onMade: (p: Project) => void
  api: ViewProps["api"]
}) {
  const [name, setName] = useState("")
  const [description, setDescription] = useState("")
  const [tags, setTags] = useState<string[]>([])
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const slug = tagOf(name).slice(0, 48)
  const make = async () => {
    setBusy(true)
    setError("")
    try {
      onMade(await api.post<Project>("projects", { name, description, tags }))
    } catch (e) {
      setError(message(e))
    }
    setBusy(false)
  }
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex min-w-0 items-center gap-2 px-3 py-2">
        {narrow && <IconButton label="Back to the projects" icon={<Icon name="arrow-left" />} onClick={onCancel} />}
        <Text variant="title" className="min-w-0 flex-1 truncate">
          New project
        </Text>
        {!narrow && <IconButton label="Close" icon={<Icon name="x" />} variant="close" onClick={onCancel} />}
      </div>
      <Separator />
      <ScrollArea className="min-h-0 flex-1">
        <form
          className="flex flex-col gap-4 p-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (name.trim() && !busy) void make()
          }}
        >
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="project-name">Name</Label>
            <Input id="project-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="Glitch / Channel 404" autoFocus />
            <Text variant="meta" tone="muted">
              {slug ? (
                <>
                  Referred to as <Identifier>studio.project:{slug}</Identifier>
                </>
              ) : (
                "The slug is made from the name."
              )}
            </Text>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="project-description">Description</Label>
            <Textarea id="project-description" rows={3} value={description} onChange={(e) => setDescription(e.target.value)} placeholder="What it is for" />
          </div>
          <div className="flex flex-col gap-1.5">
            <SectionLabel>Tags</SectionLabel>
            <TagEditor tags={tags} known={known} onChange={setTags} busy={busy} />
            <Text variant="meta" tone="muted">
              Buckets the spend is tied to. Every media call under the project carries them.
            </Text>
          </div>
          {error && (
            <Text tone="muted" role="status">
              {error}
            </Text>
          )}
          <div className="flex flex-wrap gap-2">
            <Button type="submit" disabled={!name.trim() || busy} aria-busy={busy || undefined}>
              {busy ? <Spinner /> : <Icon name="plus" />}
              Create
            </Button>
            <Button type="button" variant="outline" onClick={onCancel}>
              Cancel
            </Button>
          </div>
        </form>
      </ScrollArea>
    </div>
  )
}

// ---- the detail pane -----------------------------------------------------------------------

/** One asset of the project: its preview (an image) or what stands for it, opened in Assets on click. */
function AssetTile({ a, onOpen }: { a: AssetItem; onOpen: () => void }) {
  const [info, setInfo] = useState<Asset | null>(null)
  const [broken, setBroken] = useState(false)
  useEffect(() => {
    let live = true
    fetch(`/api/m/assets/asset/${enc(a.suite)}/${enc(a.asset_id)}`)
      .then((r) => (r.ok ? (r.json() as Promise<Asset>) : null))
      .then((d) => live && setInfo(d))
      .catch(() => {})
    return () => {
      live = false
    }
  }, [a.suite, a.asset_id])
  const image = a.suite === "design" && (!info || info.kind === "raster" || info.format === "svg")
  const small = (info?.width ?? 999) <= 128 && (info?.height ?? 999) <= 128
  return (
    <Item
      as="button"
      variant="outline"
      size="xs"
      onClick={onOpen}
      className="min-w-0 flex-col flex-nowrap items-stretch overflow-hidden"
      title={info?.prompt || a.asset_id}
    >
      <div className="flex aspect-square w-full items-center justify-center overflow-hidden">
        {image && !broken ? (
          <img
            src={`/api/m/assets/file/${enc(a.suite)}/${enc(a.asset_id)}`}
            alt={info?.prompt || a.asset_id}
            loading="lazy"
            onError={() => setBroken(true)}
            className={`max-h-full max-w-full object-contain ${small ? "[image-rendering:pixelated] size-full" : ""}`}
          />
        ) : (
          <Icon name={a.suite === "audio" ? "audio-lines" : "file"} className="size-8" aria-hidden="true" />
        )}
      </div>
      <ItemContent className="w-full min-w-0">
        <ItemDescription className="w-full min-w-0 truncate">{a.asset_id}</ItemDescription>
        <ItemDescription className="w-full min-w-0 truncate">{[a.made ? "made" : "", a.assigned ? "assigned" : ""].filter(Boolean).join(" · ")}</ItemDescription>
      </ItemContent>
    </Item>
  )
}

const NO_KIT = "_none"

/** Ids as a quiet list of badges, or a dash. */
function Ids({ ids }: { ids: string[] }) {
  if (ids.length === 0) return <Text tone="muted">none</Text>
  return (
    <span className="inline-flex min-w-0 flex-wrap gap-1">
      {ids.map((id) => (
        <Badge key={id} size="xs" variant="outline">
          {id}
        </Badge>
      ))}
    </span>
  )
}

/**
 * The project's media Kit, read-only (the design suite owns it; Studio does not edit Kits), and
 * the field that points the project at one or clears it. The server checks the slug against the
 * design suite's Kits.
 */
function KitSection({ d, busy, onSet, api }: { d: Detail; busy: boolean; onSet: (kit: string) => void; api: ViewProps["api"] }) {
  const [kits, setKits] = useState<KitEntry[] | null>(null)
  const [kitsError, setKitsError] = useState("")
  useEffect(() => {
    let live = true
    api.get<{ kits: KitEntry[] }>("kits").then(
      (r) => {
        if (!live) return
        setKits(r.kits)
        setKitsError("")
      },
      (e) => live && setKitsError(message(e)),
    )
    return () => {
      live = false
    }
  }, [api, d.slug])
  const k = d.kit_info
  const usable = (kits ?? []).filter((x) => !x.archived && !x.error)
  const options = [
    { value: NO_KIT, label: "No Kit" },
    ...usable.map((x) => ({ value: x.slug, label: x.title ? `${x.slug} · ${x.title}` : x.slug })),
    ...(d.kit && !usable.some((x) => x.slug === d.kit) ? [{ value: d.kit, label: d.kit }] : []),
  ]
  return (
    <section className="flex flex-col gap-2" aria-label="Kit">
      <SectionLabel>Kit</SectionLabel>
      {d.kit && k ? (
        <div className="flex min-w-0 flex-col gap-1.5" data-kit={k.slug} data-kit-version={k.version}>
          <KeyValueStrip
            density="compact"
            items={[
              { id: "slug", label: "Kit", value: <Identifier>{k.slug}</Identifier> },
              { id: "version", label: "Version", value: `v${k.version}${k.versions.length > 1 ? ` of ${k.versions.length}` : ""}` },
              { id: "title", label: "Title", value: k.title || "untitled" },
            ]}
          />
          <KeyValueStrip
            density="compact"
            items={[
              { id: "identities", label: "Identities", value: <Ids ids={k.identities.map((i) => i.id)} /> },
              { id: "variants", label: "Variants", value: <Ids ids={k.variants} /> },
              { id: "voices", label: "Voices", value: <Ids ids={k.voice_cast.map((v) => v.id)} /> },
            ]}
          />
        </div>
      ) : d.kit ? (
        <Text variant="meta" tone="muted" role="status">
          {d.kit}: {d.kit_note ?? "not read"}
        </Text>
      ) : (
        <Text variant="meta" tone="muted">
          No Kit. Point the project at one of the design suite's Kits and its image and voice calls use it.
        </Text>
      )}
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        <Label className="shrink-0">Use Kit</Label>
        {kits ? (
          <Select value={d.kit || NO_KIT} onValueChange={(v) => onSet(v === NO_KIT || v == null ? "" : String(v))} items={options}>
            <SelectTrigger size="sm" aria-label="Kit" className="max-w-64 min-w-32" disabled={busy}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {options.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        ) : kitsError ? (
          <>
            <Text variant="meta" tone="muted" className="min-w-0 flex-1">
              The design suite's Kits could not be listed: {kitsError}
            </Text>
            {d.kit && (
              <Button size="xs" variant="outline" disabled={busy} onClick={() => onSet("")}>
                Clear
              </Button>
            )}
          </>
        ) : (
          <Spinner />
        )}
      </div>
      <Text variant="meta" tone="muted">
        Kits are made and versioned in the design suite. Each call pins the version current then.
      </Text>
    </section>
  )
}

function DetailPane({
  d,
  known,
  narrow,
  onBack,
  onChanged,
  api,
  desk,
}: {
  d: Detail
  known: string[]
  narrow: boolean
  onBack: () => void
  onChanged: () => void
  api: ViewProps["api"]
  desk: ViewProps["desk"]
}) {
  const [description, setDescription] = useState(d.description)
  const [busy, setBusy] = useState(false)
  const [note, setNote] = useState("")
  const [ref, setRef] = useState("")
  const [label, setLabel] = useState("")
  useEffect(() => {
    setDescription(d.description)
    setNote("")
  }, [d.slug, d.description])

  const act = async (what: () => Promise<unknown>, done?: string) => {
    setBusy(true)
    setNote("")
    try {
      await what()
      if (done) setNote(done)
      onChanged()
    } catch (e) {
      setNote(message(e))
    }
    setBusy(false)
  }
  const base = `project/${enc(d.slug)}`
  const update = (patch: Record<string, unknown>, done?: string) => act(() => api.post(base, patch), done)
  const addLink = () =>
    act(async () => {
      await api.post(`${base}/links`, { ref, label })
      setRef("")
      setLabel("")
    })
  const openAsset = (a: AssetItem) => {
    void desk.open("assets", { args: { selected: `${a.suite}/${a.asset_id}` } })
  }
  const dirty = description !== d.description
  const archived = d.status === "archived"

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex min-w-0 items-center gap-2 px-3 py-2">
        {narrow && <IconButton label="Back to the projects" icon={<Icon name="arrow-left" />} onClick={onBack} />}
        <Icon name="folder-kanban" className="size-4 shrink-0" aria-hidden="true" />
        <Text variant="title" className="min-w-0 flex-1 truncate">
          {d.name}
        </Text>
        {d.current && (
          <Badge size="xs" tone="info" dot>
            current
          </Badge>
        )}
        {archived && (
          <Badge size="xs" tone="neutral">
            archived
          </Badge>
        )}
        {!narrow && <IconButton label="Close" icon={<Icon name="x" />} variant="close" onClick={onBack} />}
      </div>
      <Separator />
      <ScrollArea className="min-h-0 flex-1">
        <div className="flex flex-col gap-5 p-3">
          <div className="flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              variant={d.current ? "outline" : "default"}
              onClick={() => void act(() => api.post("current", { slug: d.current ? "" : d.slug }))}
              disabled={busy || archived}
              title={archived ? "An archived project cannot be current." : undefined}
            >
              <Icon name={d.current ? "circle-off" : "crosshair"} />
              {d.current ? "Clear current" : "Set as current"}
            </Button>
            <Button size="sm" variant="outline" disabled={busy} onClick={() => update({ status: archived ? "active" : "archived" })}>
              <Icon name={archived ? "archive-restore" : "archive"} />
              {archived ? "Restore" : "Archive"}
            </Button>
            <Identifier className="min-w-0 truncate">{d.ref}</Identifier>
          </div>
          {note && (
            <Text variant="meta" tone="muted" role="status">
              {note}
            </Text>
          )}

          <section className="flex flex-col gap-1.5">
            <SectionLabel>Description</SectionLabel>
            <Textarea rows={3} value={description} onChange={(e) => setDescription(e.target.value)} placeholder="What it is for" aria-label="Description" />
            {dirty && (
              <div className="flex gap-2">
                <Button size="xs" disabled={busy} onClick={() => update({ description }, "Saved.")}>
                  Save
                </Button>
                <Button size="xs" variant="ghost" disabled={busy} onClick={() => setDescription(d.description)}>
                  Discard
                </Button>
              </div>
            )}
          </section>

          <section className="flex flex-col gap-1.5">
            <SectionLabel>Tags</SectionLabel>
            <TagEditor tags={d.tags} known={known} busy={busy} onChange={(tags) => void update({ tags })} />
            <Text variant="meta" tone="muted">
              New calls carry the tags; calls already made keep the ones they were recorded with.
            </Text>
          </section>

          <KitSection d={d} busy={busy} api={api} onSet={(kit) => void update({ kit }, kit ? `Kit set to ${kit}.` : "Kit cleared.")} />

          <section className="flex flex-col gap-2">
            <SectionLabel>Spend</SectionLabel>
            {d.spend ? (
              <>
                <KeyValueStrip
                  density="compact"
                  items={[
                    { id: "today", label: "Today", value: money(d.spend.today_usd) },
                    { id: "week", label: "7 days", value: money(d.spend.week_usd) },
                    { id: "all", label: "All time", value: money(d.spend.all_usd) },
                    { id: "calls", label: "Calls", value: String(d.spend.calls) },
                  ]}
                />
                {d.spend.by_provider.length > 0 && (
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Provider</TableHead>
                        <TableHead className="w-20 text-right">Calls</TableHead>
                        <TableHead className="w-24 text-right">Spend</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {d.spend.by_provider.map((p) => (
                        <TableRow key={`${p.suite}/${p.provider}`}>
                          <TableCell>
                            {p.provider || "unknown"} <Text tone="muted">({p.suite})</Text>
                          </TableCell>
                          <TableCell className="text-right tabular-nums">{p.calls}</TableCell>
                          <TableCell className="text-right tabular-nums">{money(p.usd)}</TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                )}
                {d.spend.by_tag.length > 0 && (
                  <Table>
                    <TableHeader>
                      <TableRow>
                        <TableHead>Tag</TableHead>
                        <TableHead className="w-20 text-right">Calls</TableHead>
                        <TableHead className="w-24 text-right">Spend</TableHead>
                      </TableRow>
                    </TableHeader>
                    <TableBody>
                      {d.spend.by_tag.map((g) => (
                        <TableRow key={g.key}>
                          <TableCell>{g.key}</TableCell>
                          <TableCell className="text-right tabular-nums">{g.calls}</TableCell>
                          <TableCell className="text-right tabular-nums">{money(g.usd)}</TableCell>
                        </TableRow>
                      ))}
                    </TableBody>
                  </Table>
                )}
                {d.spend.calls === 0 && (
                  <Text variant="meta" tone="muted">
                    No calls under this project yet. Generate with it current (or pass it) and they show here.
                  </Text>
                )}
              </>
            ) : (
              <Text variant="meta" tone="muted">
                {d.spend_note ?? "No spend to show."}
              </Text>
            )}
          </section>

          <section className="flex flex-col gap-2">
            <SectionLabel trailing={<Text variant="meta" tone="muted">{d.assets.length}</Text>}>Assets</SectionLabel>
            {d.assets.length === 0 ? (
              <Text variant="meta" tone="muted">
                Nothing yet. What is made under the project shows here; add others from Assets ("Add to project").
              </Text>
            ) : (
              <div className="grid grid-cols-[repeat(auto-fill,minmax(7rem,1fr))] gap-2">
                {d.assets.slice(0, 60).map((a) => (
                  <AssetTile key={`${a.suite}/${a.asset_id}`} a={a} onOpen={() => openAsset(a)} />
                ))}
              </div>
            )}
          </section>

          <section className="flex flex-col gap-2">
            <SectionLabel>Related</SectionLabel>
            {d.links.length === 0 && (
              <Text variant="meta" tone="muted">
                Nothing linked yet: Tesseract records, Align proposals, notes, other projects.
              </Text>
            )}
            {d.links.map((l) => (
              <div key={l.ref} className="flex min-w-0 items-center gap-2">
                <span className="min-w-0 flex-1 truncate">
                  <RefChip refText={l.ref} />
                  {l.label && (
                    <Text tone="muted" className="ml-2">
                      {l.label}
                    </Text>
                  )}
                </span>
                <Text variant="meta" tone="muted" className="shrink-0">
                  {l.added_by}
                </Text>
                <IconButton
                  label={`Unlink ${l.ref}`}
                  icon={<Icon name="x" />}
                  size="icon-xs"
                  disabled={busy}
                  onClick={() => void act(() => api.del(`${base}/links?ref=${enc(l.ref)}`))}
                />
              </div>
            ))}
            <form
              className="flex flex-wrap items-center gap-2"
              onSubmit={(e) => {
                e.preventDefault()
                if (ref.trim() && !busy) void addLink()
              }}
            >
              <Input
                controlSize="xs"
                value={ref}
                onChange={(e) => setRef(e.target.value)}
                placeholder="tesseract:01…, align:ap_…, a path, studio.project:…"
                aria-label="Reference to add"
                className="min-w-48 flex-1"
              />
              <Input controlSize="xs" value={label} onChange={(e) => setLabel(e.target.value)} placeholder="Label" aria-label="Label" className="w-32" />
              <Button type="submit" size="xs" variant="outline" disabled={!ref.trim() || busy}>
                <Icon name="link" />
                Add
              </Button>
            </form>
          </section>
          <MetaLine items={[`Created ${new Date(d.created_at).toLocaleDateString()}`, `updated ${new Date(d.updated_at).toLocaleString()}`]} />
        </div>
      </ScrollArea>
    </div>
  )
}

// ---- the view ------------------------------------------------------------------------------

function Projects({ win, desk, api }: ViewProps) {
  const [query, setQuery] = useState("")
  const [tag, setTag] = useState(ALL)
  const [archived, setArchived] = useState(false)
  const [list, setList] = useState<List | null>(null)
  const [error, setError] = useState("")
  const argSlug = typeof win.args?.project === "string" ? (win.args.project as string) : ""
  const [selected, setSelected] = useState<string>(argSlug)
  const [creating, setCreating] = useState(false)
  const [detail, setDetail] = useState<Detail | null>(null)
  const [detailError, setDetailError] = useState("")
  // Opened again on another project (a cite chip's Open): follow it.
  useEffect(() => {
    if (argSlug) {
      setSelected(argSlug)
      setCreating(false)
    }
  }, [argSlug])

  const root = useRef<HTMLDivElement>(null)
  const narrow = useWidth(root) < NARROW

  const load = useCallback(() => {
    const p = new URLSearchParams({ status: archived ? "all" : "active" })
    api.get<List>(`list?${p}`).then(
      (l) => {
        setList(l)
        setError("")
      },
      (e) => setError(message(e)),
    )
  }, [api, archived])
  useEffect(load, [load])

  const loadDetail = useCallback(() => {
    if (!selected) {
      setDetail(null)
      return
    }
    api.get<Detail>(`project/${enc(selected)}`).then(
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
  useEvent("projects.changed", refresh)
  useEvent("media.changed", refresh)

  useEffect(
    () => desk.report(win.id, { kind: "data", ref: selected ? `studio.project:${selected}` : "projects:list" }),
    [desk, win.id, selected],
  )

  const known = useMemo(() => (list?.tags ?? []).map((t) => t.tag), [list])
  const shown = useMemo(() => {
    const q = query.trim().toLowerCase()
    return (list?.projects ?? []).filter(
      (p) =>
        (tag === ALL || p.tags.includes(tag)) &&
        (!q || `${p.name} ${p.slug} ${p.description} ${p.tags.join(" ")}`.toLowerCase().includes(q)),
    )
  }, [list, query, tag])

  const showDetail = selected !== "" || creating
  const showList = !narrow || !showDetail
  const current = list?.projects.find((p) => p.current)

  let body: ReactNode
  if (!list) {
    body = <div className="flex h-full items-center justify-center p-6">{error ? <Text tone="muted">{error}</Text> : <Spinner />}</div>
  } else if (list.projects.length === 0) {
    body = (
      <Empty>
        <EmptyHeader>
          <EmptyTitle>No projects yet</EmptyTitle>
          <EmptyDescription>
            A project is what work is for: the Glitch / Channel 404 series, game dev assets. Media calls made while it is current are recorded under it,
            with its tags.
          </EmptyDescription>
        </EmptyHeader>
        <Button
          size="sm"
          onClick={() => {
            setSelected("")
            setCreating(true)
          }}
        >
          <Icon name="plus" />
          New project
        </Button>
      </Empty>
    )
  } else {
    body = (
      <div className="flex flex-col gap-1 p-2">
        {shown.length === 0 && (
          <Text tone="muted" className="p-2">
            Nothing matches.
          </Text>
        )}
        {shown.map((p) => (
          <ProjectRow
            key={p.slug}
            p={p}
            selected={p.slug === selected}
            onSelect={() => {
              setCreating(false)
              setSelected(p.slug)
            }}
          />
        ))}
        {list.no_project && list.no_project.all_usd > 0 && (
          <Text variant="meta" tone="muted" className="px-2 pt-2">
            Under no project: today {money(list.no_project.today_usd)} · 7 days {money(list.no_project.week_usd)} · all time {money(list.no_project.all_usd)}
          </Text>
        )}
        {list.spend_note && (
          <Text variant="meta" tone="muted" className="px-2 pt-2">
            {list.spend_note}
          </Text>
        )}
      </div>
    )
  }

  return (
    <div ref={root} className="flex h-full min-h-0 flex-col">
      {showList && (
        <ViewHeader
          title="Projects"
          description={
            narrow
              ? undefined
              : current
                ? `Current: ${current.name}. Media calls are recorded under it and its tags.`
                : "No current project: media calls are recorded under none."
          }
          primaryAction={{
            id: "new",
            label: "New project",
            icon: <Icon name="plus" />,
            onSelect: () => {
              setSelected("")
              setCreating(true)
            },
          }}
        >
          <Input
            controlSize="xs"
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search projects"
            aria-label="Search projects"
            className="w-48 max-w-full"
          />
          <Select value={tag} onValueChange={(v) => setTag(String(v ?? ALL))} items={[{ value: ALL, label: "Any tag" }, ...known.map((t) => ({ value: t, label: t }))]}>
            <SelectTrigger size="sm" aria-label="Tag" className="max-w-40 min-w-24">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL}>Any tag</SelectItem>
              {(list?.tags ?? []).map((t) => (
                <SelectItem key={t.tag} value={t.tag}>
                  {t.tag} ({t.projects})
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
          <Label className="gap-1.5">
            <Switch size="sm" checked={archived} onCheckedChange={(c) => setArchived(Boolean(c))} />
            <Text variant="label" tone="muted">
              Archived
            </Text>
          </Label>
        </ViewHeader>
      )}
      <div className="flex min-h-0 flex-1">
        {showList && <ScrollArea className="min-h-0 min-w-0 flex-1">{body}</ScrollArea>}
        {showDetail && !narrow && <Separator orientation="vertical" />}
        {showDetail && (
          <aside className={narrow ? "min-h-0 w-full" : "min-h-0 w-[30rem] shrink-0"} aria-label={creating ? "New project" : "Project detail"}>
            {creating ? (
              <NewProject
                known={known}
                narrow={narrow}
                api={api}
                onCancel={() => setCreating(false)}
                onMade={(p) => {
                  setCreating(false)
                  setSelected(p.slug)
                  load()
                }}
              />
            ) : detail && detail.slug === selected ? (
              <DetailPane d={detail} known={known} narrow={narrow} onBack={() => setSelected("")} onChanged={refresh} api={api} desk={desk} />
            ) : (
              <div className="flex h-full items-center justify-center p-6">{detailError ? <Text tone="muted">{detailError}</Text> : <Spinner />}</div>
            )}
          </aside>
        )}
      </div>
    </div>
  )
}

export default { views: { "projects/main": Projects } } satisfies ModuleWeb
