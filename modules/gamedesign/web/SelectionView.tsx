import { BookOpen, Box, CircleAlert, Image as ImageIcon, Link2, Map as MapIcon } from "lucide-react"
import { Button } from "@/components/ui/button"
import { DistrictMap } from "./DistrictMap"
import { Plan, type Pack } from "./plan"
import { projectPlayer, type LinkedDraft, type PlayerPack } from "./linked"
import { type Item, type Choice, type Artwork, type SelectionPack, type planSelection } from "./selection"
import seaGlass from "./harbor/sea-glass.png"
import rose from "./harbor/rose.png"

export const catalog = {
  page: { title: "Place page", icon: BookOpen },
  map: { title: "District", icon: MapIcon },
  room: { title: "Interior", icon: Box },
  art: { title: "Artwork", icon: ImageIcon },
}
export const ids: Item[] = ["page", "map", "room", "art"]
const proofs: Record<Artwork, string> = { "Sea glass": seaGlass, Rose: rose }

// Study 44's diagram reflects the live graph. Dashed edges always require
// an explicit choice. A copied room serves both incoming links.
const nodes = [
  { id: "page", x: 66, y: 60, name: "Place" },
  { id: "map", x: 205, y: 28, name: "District" },
  { id: "room", x: 205, y: 92, name: "Interior" },
  { id: "art", x: 344, y: 92, name: "Art" },
] as const
export function Diagram({ p }: { p: ReturnType<typeof planSelection> }) {
  const line = (path: string, missing: boolean) => (
    <path
      d={path}
      fill="none"
      stroke={missing ? "var(--attention)" : "var(--primary)"}
      strokeWidth={2}
      strokeDasharray={missing ? "4 4" : undefined}
    />
  )
  const summary = [
    p.linked ? "Place links to the district and the interior." : "",
    p.items.includes("art") ? "Art needs the interior." : "",
    p.blocked || "All dependencies satisfied.",
  ].join(" ")
  return (
    <svg viewBox="0 0 410 120" role="img" aria-label={summary} className="w-full rounded-lg bg-well">
      {p.linked && (
        <>
          {line("M117 55 C142 55 129 28 152 28", p.missingMap)}
          {line("M117 65 C142 65 129 92 152 92", p.missingRoom)}
        </>
      )}
      {p.items.includes("art") && line("M258 92H291", p.missingRoom)}
      {nodes.map(({ id, x, y, name }) => {
        const selected = p.items.includes(id)
        const missing = (id === "map" && p.missingMap) || (id === "room" && p.missingRoom)
        const reused = id === "map" && p.reuse
        const color = missing
          ? "var(--attention)"
          : reused
            ? "var(--link)"
            : selected
              ? "var(--primary)"
              : "var(--muted-foreground)"
        const Icon = missing ? CircleAlert : reused ? Link2 : catalog[id].icon
        return (
          <g key={id} transform={`translate(${x} ${y})`} opacity={selected || missing || reused ? 1 : 0.55}>
            <rect
              x={-53}
              y={-19}
              width={106}
              height={38}
              rx={8}
              fill="var(--card)"
              stroke={color}
              strokeOpacity={selected ? 0.65 : 1}
              strokeDasharray={missing ? "4 3" : undefined}
            />
            <rect x={-52} y={-18} width={104} height={36} rx={7} fill={color} opacity={0.08} />
            <Icon x={-42} y={-9} width={18} height={18} color={color} />
            <text
              x={-17}
              y={5}
              className="type-body"
              fontWeight={550}
              fill={missing || reused ? color : "var(--foreground)"}
            >
              {name}
            </text>
          </g>
        )
      })}
    </svg>
  )
}

type Props = {
  source: LinkedDraft
  target?: LinkedDraft
  packet?: SelectionPack
  choice: Choice
  focus: Item
  setFocus: (id: Item) => void
  narrow: boolean
  plan: ReturnType<typeof planSelection>
}
export function SelectionView({ source, target, packet, choice, focus, setFocus, narrow, plan }: Props) {
  const marker = packet?.links.some((l) => l.to === "map" && l.via === "reuse") ?? plan.reuse
  const copied = packet?.copies
  const page = copied ? copied.page : plan.items.includes("page") ? source.place : undefined
  const district: PlayerPack["district"] | undefined =
    marker && target
      ? projectPlayer(target).district
      : copied
        ? copied.map
        : plan.items.includes("map")
          ? projectPlayer(source).district
          : undefined
  const room: Pack | undefined = copied ? copied.room : plan.items.includes("room") ? source.room : undefined
  const art = copied ? copied.art?.title : plan.items.includes("art") && plan.hasProof ? choice.art : undefined
  const available = { page, map: district, room, art }
  const visible = ids.filter((id) => !!available[id])
  const id = visible.includes(focus) ? focus : visible[0]
  const caption =
    id === "room" && room
      ? room.objects[0].title + " · r" + room.proposal.revision
      : id === "art"
        ? art + " · Local artwork reference"
        : id === "map"
          ? marker
            ? "Existing district · Reference only"
            : "District copy · Public geometry"
          : "Public text"
  return (
    <div
      className={
        narrow
          ? "flex h-72 min-w-0 flex-col overflow-hidden border-b border-border bg-desk"
          : "flex min-w-0 flex-1 flex-col bg-desk"
      }
    >
      <div className="flex min-h-10 shrink-0 items-center gap-1 overflow-x-auto border-b border-border bg-card px-2 py-1">
        {visible.map((key) => {
          const Icon = catalog[key].icon
          return (
            <Button
              size="sm"
              variant="bar"
              key={key}
              aria-pressed={id === key}
              data-on={id === key}
              onClick={() => setFocus(key)}
            >
              <Icon />
              {key === "page" ? "Page" : key === "art" ? "Art" : catalog[key].title}
            </Button>
          )
        })}
      </div>
      <div className="min-h-0 flex-1 overflow-auto p-2">
        {id === "map" && district ? (
          <DistrictMap district={district} access />
        ) : id === "art" && art ? (
          <img src={proofs[art]} alt={art + " interior proof"} className="size-full object-contain" />
        ) : id === "room" && room ? (
          <Plan pack={room} access={false} />
        ) : id === "page" && page ? (
          <article className="mx-auto max-w-xl space-y-3 p-5">
            <p className="type-eyebrow text-primary">Waterfront · Night diner</p>
            <h2 className="break-words type-heading">{page.title}</h2>
            <p className="whitespace-pre-wrap break-words type-reading text-muted-foreground">{page.description}</p>
          </article>
        ) : (
          <div className="grid h-full place-items-center type-body text-muted-foreground">
            Select an item to preview it.
          </div>
        )}
      </div>
      {id && (
        <div className="flex flex-wrap items-center justify-between gap-1 border-t border-border bg-card px-3 py-2 type-label text-muted-foreground">
          <span>{caption}</span>
          <span>{packet ? "Validated copy" : "Selection preview"}</span>
        </div>
      )}
    </div>
  )
}
