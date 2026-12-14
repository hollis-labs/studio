import { useRef, useState, type ReactNode } from "react"
import { ArrowRight, Bot, CopyPlus, DraftingCompass, FolderOpen, Map, PanelsTopLeft, Plus, Redo2 } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Item } from "@/components/ui/item"
import { SectionLabel } from "@/components/ui/section-label"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { DistrictMap, routeLength } from "./DistrictMap"
import { generate, variantNames } from "./districtModel"
import { Plan, type Pack } from "./plan"

type Props = {
  rooms: Pack[]
  width: number
  busy: boolean
  error: string
  onRoom: (variant: number | "blank") => void
  onDistrict: (variant: number) => void
  onFile: (file: File, clone: boolean) => void
  onResume?: () => void
  onAgent: () => void
}

const layouts = ([0, 1, 2] as const).map((variant) => generate(84, variant))
const empty = { w: 12, h: 8, door: { x: 5, y: 8, w: 2 }, items: [] }

// Registration marks sit outside the drawing. The plans themselves are the editor's live geometry.
function Mount({ children }: { children: ReactNode }) {
  return (
    <span aria-hidden="true" className="relative block aspect-[8/5] w-full bg-desk p-2">
      {children}
      <svg className="absolute inset-0 size-full text-primary" viewBox="0 0 160 100" fill="none">
        <path d="M4 12V4H12 M148 4H156V12 M156 88V96H148 M12 96H4V88" stroke="currentColor" opacity=".65" />
      </svg>
    </span>
  )
}

// Tint furniture groups on the blue drawing so seating layouts stay readable
// at thumbnail size. Match Plan's small view with its 9-unit trim at 48 units/m.
function RoomStudy({ room }: { room: Pack }) {
  const { w, h, items } = room.objects[0].payload
  const trim = 9 / 48
  return (
    <span className="relative block size-full">
      <Plan small blue pack={room} />
      <svg className="absolute inset-0 size-full" viewBox={[-trim, -trim, w + 2 * trim, h + 2 * trim].join(" ")}>
        {items.map((p) => {
          const round = /lamp|stool|plant/.test(p.type)
          const ink = p.type.includes("table")
            ? "var(--attention)"
            : p.type.includes("chair")
              ? "var(--link)"
              : "var(--primary)"
          return (
            <rect
              key={p.id}
              x={p.x}
              y={p.y}
              width={p.w}
              height={p.h}
              rx={round ? p.w / 2 : 0.1}
              fill={ink}
              fillOpacity={round ? 0.6 : 0.28}
              stroke={ink}
              strokeWidth={0.035}
            />
          )
        })}
      </svg>
    </span>
  )
}

export function NewDesign({ rooms, width, busy, error, onRoom, onDistrict, onFile, onResume, onAgent }: Props) {
  const [kind, setKind] = useState("room")
  const file = useRef<HTMLInputElement>(null)
  const clone = useRef(false)
  const district = kind === "district"
  const narrow = width < 610
  const stacked = width < 470 || (district && narrow)
  const templates = rooms.filter((room) => room.proposal.variant < 3).slice(0, 3)

  function browse(copy: boolean) {
    clone.current = copy
    file.current?.click()
  }

  function template(title: string, caption: string, drawing: ReactNode, select: () => void) {
    return (
      <Item
        key={title}
        as="button"
        variant="outline"
        disabled={busy}
        aria-label={"New " + kind + " · " + title}
        className={stacked ? "min-w-0 flex-nowrap" : "min-w-0 flex-col items-stretch"}
        onClick={select}
      >
        <span className={stacked ? "w-24 shrink-0" : "w-full"}>
          <Mount>{drawing}</Mount>
        </span>
        <span className="flex min-w-0 flex-1 items-center gap-1.5">
          <span className="min-w-0 flex-1">
            <span className="block type-title font-semibold group-hover/item:text-primary">{title}</span>
            <span className="block type-label text-muted-foreground">{caption}</span>
          </span>
          <ArrowRight className="size-4 shrink-0 text-primary" />
        </span>
      </Item>
    )
  }

  return (
    <div className="flex min-h-0 min-w-0 flex-1 overflow-y-auto bg-background" aria-busy={busy}>
      <div className={"mx-auto my-auto w-full max-w-5xl " + (narrow ? "space-y-4 p-3" : "space-y-6 p-6")}>
        <header className="flex flex-wrap items-center gap-3">
          <div className={narrow ? "flex basis-full items-center gap-2.5" : "flex flex-1 items-center gap-2.5"}>
            <DraftingCompass className="size-7 shrink-0 text-primary" aria-hidden />
            <h1 className="type-heading font-semibold">New Game Design</h1>
          </div>
          {onResume && (
            <Button variant="outline" disabled={busy} onClick={onResume}>
              <Redo2 /> Resume
            </Button>
          )}
          <Button variant="secondary" onClick={onAgent}>
            <Bot /> Ask agent
          </Button>
        </header>

        <section aria-label="Create a design" className="space-y-3">
          <div className="flex flex-wrap items-center gap-x-3 gap-y-2">
            <ToggleGroup
              aria-label="Design type"
              value={[kind]}
              onValueChange={(v) => {
                if (v[0]) setKind(v[0])
              }}
              spacing={0}
            >
              <ToggleGroupItem value="room">
                <PanelsTopLeft /> Room
              </ToggleGroupItem>
              <ToggleGroupItem value="district">
                <Map /> District
              </ToggleGroupItem>
            </ToggleGroup>
            <span className="type-chrome text-muted-foreground">
              {district ? "Waterfront · 900 × 560 m" : "Diner · 12 × 8 m"}
            </span>
          </div>
          <div
            className={
              "grid gap-2.5 " +
              (stacked
                ? "grid-cols-1"
                : narrow
                  ? "grid-cols-2"
                  : district || width < 830
                    ? "grid-cols-3"
                    : "grid-cols-4")
            }
          >
            {district
              ? layouts.map((map) =>
                  template(
                    variantNames[map.variant],
                    routeLength(map) + " m walk",
                    <DistrictMap district={map} small />,
                    () => onDistrict(map.variant),
                  ),
                )
              : templates.map((room) =>
                  template(
                    room.objects[0].title,
                    room.objects[0].payload.items.length + " furnishings",
                    <RoomStudy room={room} />,
                    () => onRoom(room.proposal.variant),
                  ),
                )}
            {!district &&
              (width < 610 || width >= 830) &&
              template(
                "Blank room",
                "Empty floor plan",
                <span className="relative block size-full">
                  <Plan small blue pack={empty} />
                  <Plus className="absolute inset-0 m-auto size-5 text-primary" />
                </span>,
                () => onRoom("blank"),
              )}
          </div>
          {!district && width >= 610 && width < 830 && (
            <Button variant="outline" className="w-full" disabled={busy} onClick={() => onRoom("blank")}>
              <Plus /> Blank room
            </Button>
          )}
        </section>

        <section aria-label="Work from a file" className="space-y-2 border-t border-border pt-3">
          <SectionLabel trailing="Room or district · JSON">From a file</SectionLabel>
          <span hidden>
            <Input
              type="file"
              ref={file}
              accept=".json,application/json"
              aria-label="Choose design JSON"
              disabled={busy}
              onChange={(event) => {
                const selected = event.currentTarget.files?.[0]
                event.currentTarget.value = ""
                if (selected) onFile(selected, clone.current)
              }}
            />
          </span>
          <div className={narrow ? "grid gap-1.5" : "grid grid-cols-2 gap-2.5"}>
            {([false, true] as const).map((copy) => (
              <Item
                key={String(copy)}
                as="button"
                variant="muted"
                className="flex-nowrap"
                aria-label={copy ? "Clone from JSON" : "Open JSON"}
                onClick={() => browse(copy)}
                disabled={busy}
              >
                {copy ? (
                  <CopyPlus className="size-5 shrink-0 text-primary" />
                ) : (
                  <FolderOpen className="size-5 shrink-0 text-primary" />
                )}
                <span className="min-w-0 flex-1">
                  <span className="block type-body font-semibold">{copy ? "Clone" : "Open"}</span>
                  <span className="block type-label text-muted-foreground">
                    {copy ? "Start an independent copy" : "Continue the saved revision"}
                  </span>
                </span>
              </Item>
            ))}
          </div>
          {error && (
            <p role="alert" className="type-body wrap-anywhere text-destructive">
              {error}
            </p>
          )}
          {busy && (
            <p role="status" className="type-chrome text-muted-foreground">
              Preparing design…
            </p>
          )}
        </section>
      </div>
    </div>
  )
}
