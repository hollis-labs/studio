// The Spend view (media/spend): today's paid-generation spend against the daily limit, and a
// period's spend (today unless chosen) by project, by tag and by provider, narrowed to a
// project or a tag, with the recent calls and the project each was made under. It reads
// GET /spend (since, project and tag as query) and refreshes on media.changed (a call started,
// was approved, denied, finished or failed). Project names come from the projects module's
// GET /list when the app has it; without it the slugs show.
import { type ModuleWeb, useEvent, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { useCallback, useEffect, useMemo, useState } from "react"
import { Badge, type BadgeTone } from "@/components/ui/badge"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { MetaLine } from "@/components/ui/meta-line"
import { Progress, ProgressLabel, ProgressValue } from "@/components/ui/progress"
import { ScrollArea } from "@/components/ui/scroll-area"
import { SectionLabel } from "@/components/ui/section-label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Spinner } from "@/components/ui/spinner"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { Text } from "@/components/ui/text"
import { ViewHeader } from "@/components/ui/view-header"

interface Call {
  id: string
  created_at: string
  suite: string
  tool: string
  provider: string
  model: string
  summary: string
  estimate_usd: number
  actual_usd: number | null
  cost_note: string
  status: string
  cost_is_estimate: boolean
  error?: string
  project: string
  tags: string[]
}

interface ProviderSpend {
  suite: string
  provider: string
  calls: number
  usd: number
}

interface GroupSpend {
  key: string
  calls: number
  usd: number
}

interface Summary {
  day: string
  timezone: string
  spend_today_usd: number
  daily_limit_usd: number
  per_call_limit_usd: number
  remaining_today_usd: number
  filter: { project?: string; tag?: string; since: string }
  period_usd: number
  period_calls: number
  by_provider: ProviderSpend[]
  by_project: GroupSpend[]
  by_tag: GroupSpend[]
  recent: Call[]
  note: string
}

function money(v: number): string {
  if (v > 0 && v < 0.01) return `$${v.toFixed(4)}`
  return `$${v.toFixed(2)}`
}

const STATUS: Record<string, { label: string; tone: BadgeTone }> = {
  approved_auto: { label: "running", tone: "info" },
  approved_by_owner: { label: "running (approved)", tone: "info" },
  done: { label: "done", tone: "success" },
  denied: { label: "denied", tone: "warning" },
  failed: { label: "failed", tone: "destructive" },
  unknown: { label: "outcome unknown", tone: "warning" },
}

/** The cost a row counts at: what the suite reported, else the estimate. */
function rowCost(c: Call): number {
  if (c.status === "denied" || c.status === "failed") return c.actual_usd ?? 0
  return c.actual_usd ?? c.estimate_usd
}

function time(iso: string): string {
  const d = new Date(iso)
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })
}

const ANY = "_any"
const PERIODS = [
  { value: "today", label: "Today" },
  { value: "7d", label: "7 days" },
  { value: "30d", label: "30 days" },
  { value: "all", label: "All time" },
]

function Filter({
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
    <Select value={value} onValueChange={(v) => onChange(String(v ?? ANY))} items={items}>
      <SelectTrigger size="sm" aria-label={label} className="max-w-48 min-w-24">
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

/** A breakdown by project or by tag. */
function Groups({ rows, label, name }: { rows: GroupSpend[]; label: string; name: (key: string) => string }) {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>{label}</TableHead>
          <TableHead className="text-right">Calls</TableHead>
          <TableHead className="text-right">Spend</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {rows.map((g) => (
          <TableRow key={g.key}>
            <TableCell>{name(g.key)}</TableCell>
            <TableCell className="text-right tabular-nums">{g.calls}</TableCell>
            <TableCell className="text-right tabular-nums">{money(g.usd)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

const uniq = (xs: string[]) => [...new Set(xs.filter(Boolean))]

function SpendView({ win, desk, api }: ViewProps) {
  const [data, setData] = useState<Summary | null>(null)
  const [error, setError] = useState("")
  const [since, setSince] = useState("today")
  const [project, setProject] = useState(ANY)
  const [tag, setTag] = useState(ANY)
  // Project names, from the projects module when the app has it; the projects and tags to filter by.
  const [names, setNames] = useState<Record<string, string>>({})
  const [known, setKnown] = useState<{ projects: string[]; tags: string[] }>({ projects: [], tags: [] })

  const query = useMemo(() => {
    const p = new URLSearchParams({ since })
    if (project !== ANY) p.set("project", project)
    if (tag !== ANY) p.set("tag", tag)
    return `spend?${p}`
  }, [since, project, tag])

  const load = useCallback(() => {
    api.get<Summary>(query).then(
      (s) => {
        setData(s)
        setError("")
      },
      (e: unknown) => setError(e instanceof Error ? e.message : String(e)),
    )
  }, [api, query])

  const loadKnown = useCallback(() => {
    fetch("/api/m/projects/list?status=all")
      .then((r) => (r.ok ? (r.json() as Promise<{ projects: { slug: string; name: string }[]; tags: { tag: string }[] }>) : null))
      .then((l) => {
        if (!l) return
        setNames(Object.fromEntries(l.projects.map((p) => [p.slug, p.name])))
        setKnown((k) => ({ projects: uniq([...k.projects, ...l.projects.map((p) => p.slug)]), tags: uniq([...k.tags, ...l.tags.map((t) => t.tag)]) }))
      })
      .catch(() => {})
    // Every project and tag the ledger has seen, too.
    api.get<Summary>("spend?since=all&limit=0").then(
      (s) =>
        setKnown((k) => ({
          projects: uniq([...k.projects, ...s.by_project.map((g) => g.key)]),
          tags: uniq([...k.tags, ...s.by_tag.map((g) => g.key)]),
        })),
      () => {},
    )
  }, [api])

  useEffect(load, [load])
  useEffect(loadKnown, [loadKnown])
  useEvent("media.changed", () => {
    load()
    loadKnown()
  })
  useEvent("projects.changed", loadKnown)
  useEffect(() => desk.report(win.id, { kind: "data", ref: "media:spend" }), [desk, win.id])

  if (!data) {
    return (
      <div className="flex h-full items-center justify-center">
        {error ? <Text tone="muted">{error}</Text> : <Spinner />}
      </div>
    )
  }

  const projectName = (key: string) => (key === "" || key === "none" ? "No project" : (names[key] ?? key))
  const pct = data.daily_limit_usd > 0 ? Math.min(100, (data.spend_today_usd / data.daily_limit_usd) * 100) : data.spend_today_usd > 0 ? 100 : 0
  const tone: BadgeTone = pct >= 100 ? "destructive" : pct >= 80 ? "warning" : "neutral"
  const periodLabel = PERIODS.find((p) => p.value === data.filter.since)?.label ?? data.filter.since
  const narrowed = [data.filter.project ? projectName(data.filter.project) : "", data.filter.tag ? `tag ${data.filter.tag}` : ""].filter(Boolean)

  return (
    <div className="flex h-full min-h-0 flex-col">
      <ViewHeader
        title="Media spend"
        description={`Paid generation through the design and audio suites. The day is ${data.day} (${data.timezone}).`}
      >
        <Filter label="Period" value={since} onChange={setSince} items={PERIODS} />
        <Filter
          label="Project"
          value={project}
          onChange={setProject}
          items={[{ value: ANY, label: "Any project" }, { value: "none", label: "No project" }, ...known.projects.map((p) => ({ value: p, label: projectName(p) }))]}
        />
        <Filter label="Tag" value={tag} onChange={setTag} items={[{ value: ANY, label: "Any tag" }, ...known.tags.map((t) => ({ value: t, label: t }))]} />
      </ViewHeader>
      <ScrollArea className="min-h-0 flex-1">
        <div className="flex flex-col gap-5 p-3">
          {error && <Text tone="muted">{error}</Text>}
          <section className="flex flex-col gap-2">
            <SectionLabel>Today</SectionLabel>
            <Progress value={pct} tone={tone} aria-label="Today's spend against the daily limit">
              <ProgressLabel>
                {money(data.spend_today_usd)} of {money(data.daily_limit_usd)}
              </ProgressLabel>
              <ProgressValue />
            </Progress>
            <KeyValueStrip
              density="compact"
              items={[
                { id: "remaining", label: "Remaining", value: money(data.remaining_today_usd) },
                { id: "daily", label: "Daily limit", value: money(data.daily_limit_usd) },
                { id: "per-call", label: "Per-call limit", value: money(data.per_call_limit_usd) },
              ]}
            />
            <MetaLine items={[data.note, "Over either limit, the owner is asked on a card first."]} />
          </section>

          <section className="flex flex-col gap-2">
            <SectionLabel>{["Period: " + periodLabel, ...narrowed].join(" · ")}</SectionLabel>
            <KeyValueStrip
              density="compact"
              items={[
                { id: "spend", label: "Spend", value: money(data.period_usd) },
                { id: "calls", label: "Calls", value: String(data.period_calls) },
              ]}
            />
          </section>

          <section className="flex flex-col gap-2">
            <SectionLabel>By project</SectionLabel>
            {data.by_project.length === 0 ? (
              <Text tone="muted">Nothing spent in this period.</Text>
            ) : (
              <Groups rows={data.by_project} label="Project" name={projectName} />
            )}
          </section>

          <section className="flex flex-col gap-2">
            <SectionLabel>By tag</SectionLabel>
            {data.by_tag.length === 0 ? (
              <Text tone="muted">No tagged calls in this period.</Text>
            ) : (
              <>
                <Groups rows={data.by_tag} label="Tag" name={(k) => k} />
                <MetaLine items={["A call with two tags counts under each."]} />
              </>
            )}
          </section>

          <section className="flex flex-col gap-2">
            <SectionLabel>By provider</SectionLabel>
            {data.by_provider.length === 0 ? (
              <Text tone="muted">Nothing spent in this period.</Text>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Suite</TableHead>
                    <TableHead>Provider</TableHead>
                    <TableHead className="text-right">Calls</TableHead>
                    <TableHead className="text-right">Spend</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {data.by_provider.map((p) => (
                    <TableRow key={`${p.suite}/${p.provider}`}>
                      <TableCell>{p.suite}</TableCell>
                      <TableCell>{p.provider || "unknown"}</TableCell>
                      <TableCell className="text-right">{p.calls}</TableCell>
                      <TableCell className="text-right">{money(p.usd)}</TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </section>

          <section className="flex flex-col gap-2">
            <SectionLabel>{narrowed.length ? `Recent calls · ${narrowed.join(" · ")}` : "Recent calls"}</SectionLabel>
            {data.recent.length === 0 ? (
              <Empty>
                <EmptyHeader>
                  <EmptyTitle>No calls yet</EmptyTitle>
                  <EmptyDescription>Agents reach paid generation only through the media tools; each call shows here with its cost.</EmptyDescription>
                </EmptyHeader>
              </Empty>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead>Tool</TableHead>
                    <TableHead className="text-right">Cost</TableHead>
                    <TableHead>Status</TableHead>
                    <TableHead>Basis</TableHead>
                    <TableHead>Provider / model</TableHead>
                    <TableHead>Project</TableHead>
                    <TableHead>Time</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {data.recent.map((c) => {
                    const st = STATUS[c.status] ?? { label: c.status, tone: "neutral" as BadgeTone }
                    return (
                      <TableRow key={c.id} title={[c.summary, c.cost_note, c.error, c.tags?.length ? `Tags: ${c.tags.join(", ")}` : ""].filter(Boolean).join("\n")}>
                        <TableCell>{c.tool}</TableCell>
                        <TableCell className="text-right">{money(rowCost(c))}</TableCell>
                        <TableCell>
                          <Badge size="xs" tone={st.tone} dot>
                            {st.label}
                          </Badge>
                        </TableCell>
                        <TableCell>
                          {c.status === "denied" || c.status === "failed" ? (
                            <Text variant="meta" tone="muted">not charged</Text>
                          ) : (
                            <Badge size="xs" tone={c.cost_is_estimate ? "attention" : "neutral"}>
                              {c.cost_is_estimate ? "estimate" : "reported"}
                            </Badge>
                          )}
                        </TableCell>
                        <TableCell>{[c.provider, c.model].filter(Boolean).join(" / ") || "unknown"}</TableCell>
                        <TableCell>{c.project ? projectName(c.project) : ""}</TableCell>
                        <TableCell>{time(c.created_at)}</TableCell>
                      </TableRow>
                    )
                  })}
                </TableBody>
              </Table>
            )}
          </section>
        </div>
      </ScrollArea>
    </div>
  )
}

export default { views: { "media/spend": SpendView } } satisfies ModuleWeb
