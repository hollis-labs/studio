// The Spend view (media/spend): today's paid-generation spend against the daily limit, the
// spend by provider, and the recent calls with their cost and status. It reads GET /spend and
// refreshes on media.changed (a call started, was approved, denied, finished or failed).
import { type ModuleWeb, useEvent, type ViewProps } from "@hollis-labs/surface-page/sdk"
import { useCallback, useEffect, useState } from "react"
import { Badge, type BadgeTone } from "@/components/ui/badge"
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty"
import { KeyValueStrip } from "@/components/ui/key-value-strip"
import { MetaLine } from "@/components/ui/meta-line"
import { Progress, ProgressLabel, ProgressValue } from "@/components/ui/progress"
import { ScrollArea } from "@/components/ui/scroll-area"
import { SectionLabel } from "@/components/ui/section-label"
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
}

interface ProviderSpend {
  suite: string
  provider: string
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
  by_provider: ProviderSpend[]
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

function SpendView({ win, desk, api }: ViewProps) {
  const [data, setData] = useState<Summary | null>(null)
  const [error, setError] = useState("")

  const load = useCallback(() => {
    api.get<Summary>("spend").then(
      (s) => {
        setData(s)
        setError("")
      },
      (e: unknown) => setError(e instanceof Error ? e.message : String(e)),
    )
  }, [api])
  useEffect(load, [load])
  useEvent("media.changed", load)
  useEffect(() => desk.report(win.id, { kind: "data", ref: "media:spend" }), [desk, win.id])

  if (!data) {
    return (
      <div className="flex h-full items-center justify-center">
        {error ? <Text tone="muted">{error}</Text> : <Spinner />}
      </div>
    )
  }

  const pct = data.daily_limit_usd > 0 ? Math.min(100, (data.spend_today_usd / data.daily_limit_usd) * 100) : data.spend_today_usd > 0 ? 100 : 0
  const tone: BadgeTone = pct >= 100 ? "destructive" : pct >= 80 ? "warning" : "neutral"

  return (
    <div className="flex h-full min-h-0 flex-col">
      <ViewHeader
        title="Media spend"
        description={`Paid generation through the design and audio suites. The day is ${data.day} (${data.timezone}).`}
      />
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
            <SectionLabel>By provider today</SectionLabel>
            {data.by_provider.length === 0 ? (
              <Text tone="muted">Nothing spent today.</Text>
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
            <SectionLabel>Recent calls</SectionLabel>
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
                    <TableHead>Time</TableHead>
                    <TableHead>Tool</TableHead>
                    <TableHead>Provider / model</TableHead>
                    <TableHead className="text-right">Cost</TableHead>
                    <TableHead>Basis</TableHead>
                    <TableHead>Status</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {data.recent.map((c) => {
                    const st = STATUS[c.status] ?? { label: c.status, tone: "neutral" as BadgeTone }
                    return (
                      <TableRow key={c.id} title={[c.summary, c.cost_note, c.error].filter(Boolean).join("\n")}>
                        <TableCell>{time(c.created_at)}</TableCell>
                        <TableCell>{c.tool}</TableCell>
                        <TableCell>{[c.provider, c.model].filter(Boolean).join(" / ") || "unknown"}</TableCell>
                        <TableCell className="text-right">{money(rowCost(c))}</TableCell>
                        <TableCell>
                          {c.status === "denied" || c.status === "failed" ? (
                            <Text variant="meta" tone="muted">not charged</Text>
                          ) : (
                            <Badge size="xs" tone={c.cost_is_estimate ? "attention" : "neutral"}>
                              {c.cost_is_estimate ? "estimate" : "reported"}
                            </Badge>
                          )}
                        </TableCell>
                        <TableCell>
                          <Badge size="xs" tone={st.tone} dot>
                            {st.label}
                          </Badge>
                        </TableCell>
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
