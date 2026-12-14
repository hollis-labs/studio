import { useId, useState, type PointerEvent } from "react"
import { LockKeyhole } from "lucide-react"

export type Fixture = { type: string; w: number; h: number }
export type Piece = Fixture & { id: string; x: number; y: number }
type Room = {
  w: number
  h: number
  door: { x: number; y: number; w: number }
  items: Piece[]
}
export type Pack = {
  version: 1
  proposal: {
    id: string
    seed: number
    variant: number
    constraints: string[]
    inputRevisions: Record<string, number>
    revision: number
    projectRef: string
    protectedIds: string[]
    selectedRegion: string
    changes: string[]
    warnings: string[]
    provenance: {
      kitRevision: string
      generator: string
      usage: string
      inputs: string[]
    }
  }
  objects: [
    { id: string; title: string; payload: Room },
    {
      id: string
      title: string
      payload: { summary: string; items: { type: string; quantity: number }[] }
    },
  ]
}
export type Camera = { x: number; y: number; zoom: number }
export const home: Camera = { x: 0, y: 0, zoom: 1 }
export const label = (type: string) =>
  type
    .replace(/^prop\./, "")
    .split(".")
    .reverse()
    .map((t) => t[0].toUpperCase() + t.slice(1))
    .join(" ")
const unit = 48
const ink = "var(--foreground)",
  paper = "var(--card)",
  water = "var(--link)",
  teal = "var(--success)",
  dim = "var(--muted-foreground)",
  violet = "var(--chart-3)"
const scale = (value: number) => value * unit

// Vector artwork in plan coordinates. All views, including the candidate miniatures,
// share these dimensions and object IDs. There is no second raster floor plan.
export function SymbolPlan({ type, w, h, blue = false }: { type: string; w: number; h: number; blue?: boolean }) {
  const round = Math.min(w, h)
  const x = w / 2,
    y = h / 2
  const lantern = type.includes("lamp"),
    plant = type.includes("plant"),
    bar = type.includes("bar"),
    table = type.includes("table"),
    stool = type.includes("stool"),
    seat = type.includes("sofa")
  const tint = blue ? water : plant || seat ? teal : lantern ? "var(--chart-2)" : bar ? water : table ? violet : ink
  const r = round * 0.42
  return (
    <g stroke={tint} strokeWidth={1.5} strokeLinejoin="round" fill={paper}>
      {lantern ? (
        <g transform={`translate(${x} ${y})`}>
          {!blue && <circle r={round * 1.3} fill={tint} stroke="none" opacity=".07" />}
          {type.includes("lantern") ? (
            <rect x={-r * 0.75} y={-r * 0.75} width={r * 1.5} height={r * 1.5} rx={3} />
          ) : (
            <circle r={r} />
          )}
          <circle r={r * 0.45} fill={tint} fillOpacity=".45" />
          {[0, 45, 90, 135, 180, 225, 270, 315].map((a) => (
            <path key={a} d={`M0 ${-r * 0.55} V${-r * 0.95}`} transform={`rotate(${a})`} />
          ))}
        </g>
      ) : plant ? (
        <g transform={`translate(${x} ${y})`}>
          <circle r={r * 0.68} />
          {[0, 1, 2, 3, 4, 5, 6].map((i) => (
            <ellipse
              key={i}
              cy={-r * 0.48}
              rx={r * 0.26}
              ry={r * 0.5}
              transform={`rotate(${i * 51})`}
              fill={tint}
              fillOpacity={i % 2 ? 0.6 : 0.28}
            />
          ))}
          <circle r={r * 0.24} fill={tint} />
        </g>
      ) : stool ? (
        <g>
          <circle cx={x} cy={y} r={r} />
          <circle cx={x} cy={y} r={r * 0.72} fill={tint} fillOpacity={type.includes("steel") ? 0.35 : 0.14} />
        </g>
      ) : (
        <g>
          <rect x={3} y={3} rx={bar ? 4 : round * 0.14} width={w - 6} height={h - 6} />
          <rect
            x={3}
            y={3}
            rx={bar ? 4 : round * 0.14}
            width={w - 6}
            height={h - 6}
            fill={tint}
            fillOpacity={blue ? 0.08 : 0.18}
          />
          {bar ? (
            <g>
              <path d={`M4 12 H${w - 4} M4 ${h - 10} H${w - 4}`} opacity=".6" />
              {[0, 1, 2].map((i) => (
                <circle key={i} cx={w * (0.23 + i * 0.27)} cy={y} r={round * 0.115} fill="none" />
              ))}
            </g>
          ) : table ? (
            <g>
              <path d={`M${x} 4 V${h - 4}`} strokeDasharray="3 4" opacity=".5" />
              {[0.25, 0.75].map((t) => (
                <g key={t}>
                  <circle cx={t * w} cy={y} r={round * 0.145} />
                  <circle cx={t * w} cy={y} r={round * 0.09} opacity=".7" />
                </g>
              ))}
            </g>
          ) : (
            <g>
              <rect x={7} y={7} width={w - 14} height={h - 17} rx={4} fill="none" opacity=".65" />
              <path d={`M4 ${h - 11} H${w - 4}`} strokeWidth={3} />
              {seat && <path d={`M${x} 7 V${h - 10}`} />}
            </g>
          )}
        </g>
      )}
    </g>
  )
}
export function SampleIcon({ piece }: { piece: Fixture }) {
  const w = scale(piece.w),
    h = scale(piece.h)
  return (
    <svg aria-hidden className="size-7 shrink-0" viewBox={`-2 -2 ${w + 4} ${h + 4}`}>
      <SymbolPlan type={piece.type} w={w} h={h} />
    </svg>
  )
}

type Gesture = {
  pointer: number
  start: DOMPoint
  subject?: Piece
  camera: Camera
  x: number
  y: number
}
type PlanProps = {
  pack: Pack | Room
  artwork?: string
  onExit?: () => void
  camera?: Camera
  blue?: boolean
  small?: boolean
  selected?: string
  disabled?: boolean
  access?: boolean
  onCamera?: (v: Camera) => void
  onChoose?: (p: Piece) => void
  onGesture?: (active: boolean) => void
  onAdd?: (type: string, x: number, y: number) => void
  onMove?: (p: Piece, x: number, y: number) => void
  onSwap?: (p: Piece, type: string) => void
}
export function Plan({
  pack,
  artwork,
  onExit,
  camera = home,
  blue = false,
  small = false,
  selected,
  disabled = false,
  access = true,
  onCamera,
  onChoose,
  onGesture,
  onMove,
  onAdd,
  onSwap,
}: PlanProps) {
  const uid = useId().replace(/:/g, "")
  const [gesture, setGesture] = useState<Gesture>()
  const [target, setTarget] = useState<string>()
  const room = "objects" in pack ? pack.objects[0] : { title: "Night diner", payload: pack }
  const { w, h, door, items } = room.payload
  const W = scale(w),
    H = scale(h),
    D = scale(door.x),
    E = D + scale(door.w)
  const margin = small ? 9 : 54
  const screenW = (W + margin * 2) / camera.zoom,
    screenH = (H + margin * 2) / camera.zoom
  const view = `${(W - screenW) / 2 + camera.x} ${(H - screenH) / 2 + camera.y} ${screenW} ${screenH}`
  const protect = (p: Piece) => "proposal" in pack && pack.proposal.protectedIds.includes(p.id)
  const itemAt = (e: EventTarget) =>
    items.find((p) => p.id === (e as Element).closest("[data-piece]")?.getAttribute("data-piece"))
  function point(e: PointerEvent<SVGSVGElement>) {
    return new DOMPoint(e.clientX, e.clientY).matrixTransform(e.currentTarget.getScreenCTM()?.inverse())
  }
  function begin(e: PointerEvent<SVGSVGElement>) {
    if (disabled || small || (!onChoose && !onCamera) || e.button !== 0 || !e.isPrimary) return
    if ((e.target as Element).closest("[data-exit]")) return
    const subject = onChoose ? itemAt(e.target) : undefined
    if (subject) {
      e.preventDefault()
      const target = (e.target as Element).closest<SVGGElement>("[data-piece]")
      target?.focus({ preventScroll: true })
      onChoose?.(subject)
      if (!onMove || protect(subject)) return
    }
    onGesture?.(true)
    e.currentTarget.setPointerCapture(e.pointerId)
    setGesture({
      pointer: e.pointerId,
      start: point(e),
      subject,
      camera,
      x: subject?.x ?? 0,
      y: subject?.y ?? 0,
    })
  }
  function drag(e: PointerEvent<SVGSVGElement>, finish = false) {
    if (!gesture || gesture.pointer !== e.pointerId) return
    const { subject, start } = gesture,
      here = point(e)
    if (subject) {
      const snap = (v: number) => Math.round(v * 2) / 2
      const x = subject.x + snap((here.x - start.x) / unit),
        y = subject.y + snap((here.y - start.y) / unit)
      if (finish && (x !== subject.x || y !== subject.y)) onMove?.(subject, x, y)
      else setGesture({ ...gesture, x, y })
    } else {
      onCamera?.({
        ...camera,
        x: Math.min(W / 2, Math.max(-W / 2, camera.x + start.x - here.x)),
        y: Math.min(H / 2, Math.max(-H / 2, camera.y + start.y - here.y)),
      })
    }
    if (finish) {
      onGesture?.(false)
      setGesture(undefined)
    }
  }
  return (
    <svg
      className={small ? "h-full w-full" : "h-full w-full touch-none select-none"}
      viewBox={view}
      role={small ? "img" : "group"}
      aria-label={room.title + " floor plan"}
      onPointerDown={begin}
      onPointerMove={(e) => drag(e)}
      onPointerUp={(e) => drag(e, true)}
      onPointerCancel={() => {
        onGesture?.(false)
        setGesture(undefined)
      }}
      onLostPointerCapture={() => {
        onGesture?.(false)
        setGesture(undefined)
      }}
      onDragOver={(e) => {
        if (!onSwap || disabled) return
        const p = itemAt(e.target)
        setTarget(p?.id)
        if (e.dataTransfer.types.includes("application/x-studio-piece") && (p ? !protect(p) : onAdd)) {
          e.preventDefault()
          e.dataTransfer.dropEffect = "copy"
        }
      }}
      onDragLeave={() => setTarget(undefined)}
      onDrop={(e) => {
        setTarget(undefined)
        const p = itemAt(e.target)
        if (!onSwap || disabled) return
        e.preventDefault()
        const type = e.dataTransfer.getData("application/x-studio-piece")
        if (type && p && !protect(p)) onSwap(p, type)
        if (type && !p && onAdd) {
          const matrix = e.currentTarget.getScreenCTM()
          if (!matrix) return
          const { x, y } = new DOMPoint(e.clientX, e.clientY).matrixTransform(matrix.inverse())
          if (x >= 0 && y >= 0 && x <= W && y <= H) onAdd(type, x / unit, y / unit)
        }
      }}
    >
      <title>
        {room.title} · {w} × {h} m · entrance on south wall
      </title>
      <defs>
        <pattern id={uid + "graph"} patternUnits="userSpaceOnUse" width={unit / 2} height={unit / 2}>
          <path d={`M0 ${unit / 2} V0 H${unit / 2}`} stroke={water} strokeWidth={1} opacity=".14" fill="none" />
        </pattern>
        <pattern id={uid + "floor"} patternUnits="userSpaceOnUse" width={unit} height={unit}>
          <path
            d={blue ? "M0 48 V0 H48" : "M0 48 V0 H48 M0 24 H48 M24 0 V24"}
            stroke={blue ? water : dim}
            strokeWidth="1"
            opacity={blue ? 0.42 : 0.18}
            fill="none"
          />
        </pattern>
      </defs>
      <rect x={-W * 5} y={-H * 5} width={W * 11} height={H * 11} fill={`url(#${uid}graph)`} />
      {/* Harbor v1 proof has 24 px left and 52 px top trim at 40 px/m.
          Keep picking, doorway and overlays in the plan's 48 units/m. */}
      {artwork ? (
        <image
          href={artwork}
          x={(-24 * unit) / 40}
          y={(-52 * unit) / 40}
          width={W + (48 * unit) / 40}
          height={H + (76 * unit) / 40}
          className="[image-rendering:pixelated]"
        />
      ) : (
        <>
          <rect x={1} y={7} width={W + 4} height={H} rx={6} fill="var(--desk)" opacity=".6" />
          <rect width={W} height={H} fill={paper} />
          <rect width={W} height={H} fill={blue ? water : dim} opacity={blue ? 0.12 : 0.045} />
          <rect width={W} height={H} fill={`url(#${uid}floor)`} />
          <path
            d={`M${D} ${H} H0 V0 H${W} V${H} H${E}`}
            stroke={blue ? water : dim}
            fill="none"
            strokeWidth={small ? 14 : 9}
            strokeLinejoin="round"
          />
          {[0.1, 0.38, 0.66].map((x) => (
            <g key={x} transform={`translate(${W * x} 0)`}>
              <path d={`M0 0 h${W * 0.22}`} stroke={paper} strokeWidth="6" />
              <path d={`M0 0 h${W * 0.22}`} stroke={water} strokeWidth="2" />
            </g>
          ))}
          {!small && access && (
            <g>
              <rect x={scale(5.25)} y={scale(3)} width={scale(1.5)} height={scale(5)} fill={teal} opacity=".06" />
              <path d="M252 384 V144 H324 V384" fill="none" stroke={teal} opacity=".45" strokeDasharray="5 6" />
              <circle cx="288" cy="222" r="23" fill={teal} fillOpacity=".1" stroke={teal} />
              <circle cx="288" cy="216" r="6" fill={teal} />
              <path d="M276 232 c0 -12 24 -12 24 0 z" fill={teal} />
              <text textAnchor="middle" x="288" y="267" fill={teal} className="type-label">
                1 m token
              </text>
            </g>
          )}
          {!small && (
            <g stroke={teal} fill="none" strokeWidth="1.6">
              <path d={`M${D} ${H} v${-unit} M${E} ${H} v${-unit}`} />
              <path strokeDasharray="4 3" d={`M${D} ${H - unit} a48 48 0 0 1 48 48 a48 48 0 0 1 48 -48`} />
            </g>
          )}
          {!small && (
            <g fill={dim} textAnchor="middle" className="type-chrome">
              <path
                d={`M0 -16 V-28 M0 -22 H${W / 2 - 39} M${W / 2 + 39} -22 H${W} M${W} -16 V-28 M-16 0 H-28 M-22 0 V${H / 2 - 28} M-22 ${H / 2 + 28} V${H} M-16 ${H} H-28`}
                fill="none"
                stroke={dim}
                strokeWidth="1"
                opacity=".72"
              />
              <text x={W / 2} y={-18}>
                {w} metres
              </text>
              <text transform={`translate(-18 ${H / 2}) rotate(-90)`}>{h} m</text>
              {!onExit && (
                <text x={(D + E) / 2} y={H + 26} fill={teal}>
                  ↑ Entry
                </text>
              )}
            </g>
          )}
        </>
      )}
      {onExit && (
        <g
          data-exit=""
          role="button"
          tabIndex={0}
          aria-label="Exit through the south door"
          className="cursor-pointer"
          onClick={onExit}
          onKeyDown={(e) => {
            if (e.key === "Enter" || e.key === " ") {
              e.preventDefault()
              if (!e.repeat) onExit()
            }
          }}
        >
          <rect x={D - 4} y={H - 20} width={E - D + 8} height={59} fill="transparent" />
          <rect x={D + 5} y={H + 9} width={E - D - 10} height={28} rx={6} fill={paper} stroke={teal} />
          <text x={(D + E) / 2} y={H + 28} textAnchor="middle" className="type-chrome" fill={teal}>
            ↓ Exit
          </text>
        </g>
      )}
      {items.map((p) => {
        const moving = gesture?.subject === p,
          active = selected === p.id || target === p.id
        const pw = scale(p.w),
          ph = scale(p.h)
        return (
          <g
            key={p.id}
            data-piece={p.id}
            transform={`translate(${scale(moving ? gesture.x : p.x)} ${scale(moving ? gesture.y : p.y)})`}
            className={
              onChoose ? (!onMove || protect(p) ? "cursor-pointer" : "cursor-grab active:cursor-grabbing") : ""
            }
            role={onChoose ? "button" : undefined}
            tabIndex={onChoose ? (disabled ? -1 : 0) : undefined}
            aria-disabled={onChoose && disabled}
            aria-pressed={onChoose ? selected === p.id : undefined}
            aria-label={`${label(p.type)} · ${p.id}${protect(p) ? " · Locked" : ""}`}
            onFocus={() => {
              if (!disabled) onChoose?.(p)
            }}
            onKeyDown={(e) => {
              if (disabled || !onChoose) return
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault()
                onChoose(p)
              }
              if (e.key.startsWith("Arrow") && !protect(p)) {
                e.preventDefault()
                onMove?.(
                  p,
                  p.x + Number(e.key === "ArrowRight") * 0.5 - Number(e.key === "ArrowLeft") * 0.5,
                  p.y + Number(e.key === "ArrowDown") * 0.5 - Number(e.key === "ArrowUp") * 0.5,
                )
              }
            }}
          >
            <title>
              {label(p.type)} · {p.id}
            </title>
            <rect width={pw} height={ph} fill="transparent" />
            <g pointerEvents="none">
              {!artwork && !blue && (
                <rect x={4} y={6} width={pw - 6} height={ph - 6} rx={5} fill="var(--desk)" opacity=".46" />
              )}
              {!artwork && <SymbolPlan type={p.type} w={pw} h={ph} blue={blue} />}
              {active && (
                <g stroke={teal} strokeWidth={2} fill={paper}>
                  <rect x={-2} y={-2} width={pw + 4} height={ph + 4} fill={teal} fillOpacity=".1" rx={5} />
                  {[0, pw].map((x) => [0, ph].map((y) => <circle key={x + "-" + y} cx={x} cy={y} r="3" />))}
                </g>
              )}
              {!small && protect(p) && (!artwork || active) && (
                <g transform={`translate(${pw - 10} -8)`}>
                  <circle cx="8" cy="8" r="12" fill={paper} stroke={water} />
                  <LockKeyhole color={water} size={16} />
                </g>
              )}
            </g>
          </g>
        )
      })}
    </svg>
  )
}
