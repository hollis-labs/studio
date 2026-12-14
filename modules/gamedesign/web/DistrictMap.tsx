import { useId, useState, type PointerEvent } from "react"
import { Coffee, Ship, KeyRound, LockKeyhole, MapPin } from "lucide-react"
import { lotName, parcelOf, useNames, variantNames, type District, type Block, type Point } from "./districtModel"
import { home, type Camera } from "./plan"

const water = "var(--link)",
  accent = "var(--primary)",
  ink = "var(--foreground)",
  muted = "var(--muted-foreground)",
  paper = "var(--desk)",
  base = "var(--card)",
  edge = "var(--border-raised)",
  pink = "var(--attention)",
  green = "var(--success)"
export const landmarks = ["ferry", "diner", "briefing"]
export const signs = { ferry: Ship, diner: Coffee, briefing: KeyRound }
function path(points: Point[]) {
  return "M" + points.map((p) => p.join(",")).join(" L")
}
type PublicPlan = Pick<District, "blocks" | "streets" | "shore">
function roadY(d: PublicPlan, id: string) {
  return d.streets.find((s) => s.id === id)!.points[0][1]
}
function gate(d: PublicPlan, b: Block): Point {
  const row = Math.floor(d.blocks.indexOf(b) / 4)
  const x = b.x + b.w / 2
  const y = [roadY(d, "upper"), 265, roadY(d, "lower"), 545][row]
  return [
    x,
    row !== 1
      ? y
      : x < 75 || x > 310
        ? 265
        : x < 120
          ? 265 + ((x - 75) * 10) / 45
          : x > 225
            ? 275 - ((x - 225) * 10) / 85
            : 275,
  ]
}
function walk(d: PublicPlan, from: Block, to: Block): Point[] {
  const [x, y] = gate(d, from),
    [a, b] = gate(d, to)
  // The street drawn by hand bends twice. Follow its vertices up to the
  // through avenue so the visual route and measured distance agree.
  const towardsAvenue = (block: Block, stop: Point): Point[] => {
    if (Math.floor(d.blocks.indexOf(block) / 4) !== 1) return [stop, [535, stop[1]]]
    const bends = d.streets[0].points.filter(([px]) => px > stop[0] && px < 535)
    return [stop, ...bends, [535, 265]]
  }
  const trail: Point[] =
    y === b
      ? [
          [x, y],
          [a, b],
        ]
      : [...towardsAvenue(from, [x, y]), ...towardsAvenue(to, [a, b]).reverse()]
  return [[x, from.y + from.h], ...trail, [a, to.y + to.h]]
}
export function routeLength(d: District) {
  const [f, t, b] = landmarks.map((id) => d.blocks.find((b) => b.id === id)!)
  return Math.round(
    [walk(d, f, t), walk(d, t, b)].reduce(
      (n, line) => n + line.slice(1).reduce((sum, p, i) => sum + Math.hypot(line[i][0] - p[0], line[i][1] - p[1]), 0),
      0,
    ),
  )
}
type Gesture = { pointer: number; start: Point; block?: Block; offset: Point }
type Props = {
  district: District | PublicPlan
  small?: boolean
  selected?: string
  marked?: string
  camera?: Camera
  access?: boolean
  preview?: boolean
  onCamera?: (c: Camera) => void
  onSelect?: (id: string) => void
  onEdit?: (id: string, x: number, y: number) => void
  onEnter?: () => void
  touring?: boolean
}
function Lot({ block: b, small }: { block: Block; small: boolean }) {
  const { w, h, use } = b
  const color =
    use === "ferry"
      ? water
      : use === "briefing"
        ? pink
        : use === "diner"
          ? accent
          : use === "park"
            ? green
            : use === "pier"
              ? water
              : muted
  const main = landmarks.includes(use)
  const Icon = signs[use as keyof typeof signs]
  const roof = use === "market" ? pink : use === "works" || use === "civic" ? water : muted
  const cols = use === "market" ? 4 : use === "works" ? 2 : 3
  return (
    <>
      <rect width={w} height={h} x={2} y={4} rx={4} fill={paper} opacity=".9" />
      <rect width={w} height={h} rx={4} fill={base} />
      <rect
        width={w}
        height={h}
        rx={4}
        fill={color}
        fillOpacity={main ? ".26" : ".1"}
        stroke={color}
        strokeOpacity={main ? 1 : 0.6}
        strokeWidth={main ? 2 : 1}
      />
      {use === "park" ? (
        <>
          <path
            d={`M0 ${h / 2} H${w / 2} L${w} ${h} M${w / 2} ${h / 2} V0`}
            stroke={green}
            strokeWidth={3}
            fill="none"
            opacity=".48"
          />
          {Array.from({ length: 9 }, (_, i) => (
            <circle
              key={i}
              cx={w * (0.09 + ((i * 47) % 80) / 100)}
              cy={h * (0.15 + ((i * 17) % 70) / 100)}
              r={Math.min(w, h) * 0.105}
              fill={green}
              opacity={0.25 + (i % 3) * 0.14}
              stroke={green}
            />
          ))}
        </>
      ) : main ? (
        <>
          <rect
            x={5}
            y={5}
            width={w - 10}
            height={h - 10}
            fill="none"
            stroke={color}
            opacity=".44"
            strokeDasharray={use === "briefing" ? "6 4" : undefined}
          />
          <Icon x={w / 2 - 13} y={h / 2 - 13} width={26} height={26} color={color} />
        </>
      ) : (
        Array.from({ length: cols }, (_, i) => (
          <g key={i} transform={`translate(${5 + ((w - 6) * i) / cols},5)`}>
            <rect
              width={(w - 6) / cols - 5}
              height={h - 10}
              fill={roof}
              opacity={0.18 + 0.065 * (i % 2)}
              rx={2}
              stroke={roof}
            />
            {use !== "works" && <path d={`M0 ${h * 0.46} h${(w - 6) / cols - 5}`} stroke={base} strokeWidth={5} />}
            <path d={`M4 4 h${Math.max(4, (w - 6) / cols - 14)}`} stroke={roof} opacity=".48" />
          </g>
        ))
      )}
      {!small && main && (
        <g transform={`translate(${w / 2} 0)`}>
          <rect x={-60} y={-13} width={120} height={24} rx={6} fill={paper} stroke={color} />
          <text textAnchor="middle" y={4} fill={ink} fontWeight={570} fontSize={14}>
            {useNames[use]}
          </text>
        </g>
      )}
      <path d={`M${w / 2 - 6} ${h} h12 l-6 7 z`} fill={main ? color : muted} />
    </>
  )
}
export function DistrictMap({
  district: d,
  selected,
  marked,
  camera = home,
  small,
  access,
  preview,
  onSelect,
  onEdit,
  onCamera,
  onEnter,
  touring,
}: Props) {
  const uid = useId().replace(/:/g, "")
  const [gesture, setGesture] = useState<Gesture>()
  const [ferry, diner, briefing] = landmarks.map((id) => d.blocks.find((b) => b.id === id)!)
  const author = "variant" in d ? d : undefined
  const locks = author?.locks ?? []
  const coast = path(d.shore)
  const width = 924 / camera.zoom,
    height = 584 / camera.zoom
  const frame = `${450 - width / 2 + camera.x} ${280 - height / 2 + camera.y} ${width} ${height}`
  const point = (e: PointerEvent<SVGSVGElement>): Point => {
    const p = new DOMPoint(e.clientX, e.clientY).matrixTransform(e.currentTarget.getScreenCTM()?.inverse())
    return [p.x, p.y]
  }
  function begin(e: PointerEvent<SVGSVGElement>) {
    if (!e.isPrimary || e.button !== 0 || (!onSelect && !touring)) return
    const target = (e.target as Element).closest<SVGGElement>("[data-parcel]")
    const block = d.blocks.find((b) => b.id === target?.dataset.parcel)
    if (block && onSelect && !touring) {
      e.preventDefault()
      target?.focus({ preventScroll: true })
      onSelect(block.id)
      if (locks.includes(block.id)) return
    }
    if (touring && block?.id === "diner") return
    e.currentTarget.setPointerCapture(e.pointerId)
    setGesture({ pointer: e.pointerId, start: point(e), offset: [0, 0], block: touring ? undefined : block })
  }
  function drag(e: PointerEvent<SVGSVGElement>, end = false) {
    if (!gesture || gesture.pointer !== e.pointerId) return
    const [x, y] = point(e),
      { start, block } = gesture
    const dx = x - start[0],
      dy = y - start[1]
    if (!block)
      onCamera?.({
        ...camera,
        x: Math.max(-400, Math.min(400, camera.x - dx)),
        y: Math.max(-250, Math.min(250, camera.y - dy)),
      })
    else {
      const offset: Point = [Math.round(dx / 5) * 5, Math.round(dy / 5) * 5]
      if (end && offset.some((n) => n !== 0)) onEdit?.(block.id, block.x + offset[0], block.y + offset[1])
      else setGesture({ ...gesture, offset })
    }
    if (end) setGesture(undefined)
  }
  const lot = selected && author ? parcelOf(author, selected) : undefined
  return (
    <svg
      viewBox={frame}
      className={small ? "size-full" : "size-full touch-none select-none"}
      role={onSelect || touring ? "group" : "img"}
      aria-label={author ? variantNames[author.variant] + " district plan" : "Waterfront district plan"}
      onPointerDown={begin}
      onPointerMove={(e) => drag(e)}
      onPointerUp={(e) => drag(e, true)}
      onPointerCancel={() => setGesture(undefined)}
      onLostPointerCapture={() => setGesture(undefined)}
    >
      <defs>
        <pattern id={uid + "grid"} width={28} height={28} patternUnits="userSpaceOnUse">
          <path d="M28 0H0V28" stroke={accent} opacity=".12" strokeWidth={1} fill="none" />
        </pattern>
        <pattern id={uid + "ripples"} width={65} height={52} patternUnits="userSpaceOnUse">
          <path d="M4 16q6 4 12 0t12 0M38 38h18" stroke={water} opacity=".25" strokeWidth={1.5} fill="none" />
        </pattern>
      </defs>
      <rect x={-2400} y={-2400} width={4800} height={4800} fill={`url(#${uid}grid)`} />
      <rect width={900} height={560} fill={water} opacity=".1" />
      <rect width={900} height={560} fill={`url(#${uid}ripples)`} />
      {[40, 22, 9].map((n, i) => (
        <path
          key={n}
          d={coast}
          transform={`translate(${n})`}
          fill="none"
          stroke={water}
          strokeWidth={2}
          opacity={0.16 + 0.1 * i}
        />
      ))}
      <path d={coast + " H0 V0 Z"} stroke={water} strokeWidth={2} fill={base} />
      <path d={coast + " H0 V0 Z"} fill={`url(#${uid}grid)`} />
      {d.streets.map((s) => (
        <path
          key={s.id}
          d={path(s.points)}
          fill="none"
          stroke={edge}
          strokeWidth={s.id === "bridge" ? 24 : 16}
          strokeLinejoin="round"
        />
      ))}
      {d.streets.map((s) => (
        <path
          key={s.id}
          d={path(s.points)}
          fill="none"
          stroke={locks.includes(s.id) ? water : muted}
          strokeWidth={locks.includes(s.id) ? 3 : 1.5}
          strokeDasharray={locks.includes(s.id) ? undefined : "7 7"}
          opacity=".7"
        />
      ))}
      <g stroke={water} fill="none">
        <path d="M690 254H900 M690 276H900" strokeWidth={3} />
        {[770, 840].map((x) => (
          <path key={x} d={`M${x} 245 V285 M${x - 5} 245 V285`} strokeWidth={3} />
        ))}
        <path d={`M${ferry.x + ferry.w} ${ferry.y + ferry.h / 2} H805 v34`} strokeWidth={10} />
        <g transform={`translate(830 ${ferry.y + ferry.h / 2})`}>
          <path d="M-12 35V-20L0 -35L12 -20V35Z" fill={water} fillOpacity=".26" strokeWidth={2} />
          <rect x={-7} y={-12} width={14} height={28} rx={3} fill={water} opacity=".65" />
        </g>
        {d.blocks[15].use === "pier" && (
          <path d={`M620 ${d.blocks[15].y + d.blocks[15].h / 2}H818m-8 -24v48m-36 -48v48`} strokeWidth={8} />
        )}
      </g>
      {d.blocks.map((b) => {
        const [x, y] = gate(d, b)
        return <path key={b.id} d={`M${x} ${b.y + b.h} V${y}`} stroke={muted} opacity=".65" strokeWidth={4} />
      })}
      {access &&
        (author ? [walk(d, ferry, diner), walk(d, diner, briefing)] : [walk(d, ferry, diner)]).map((points, i) => (
          <g key={i}>
            <path d={path(points)} stroke={paper} strokeWidth={7} fill="none" />
            <path d={path(points)} stroke={accent} strokeDasharray="8 4" strokeWidth={4} fill="none" />
            {points.slice(1, -1).map(([x, y], j) => (
              <circle key={j} cx={x} cy={y} r={4} fill={paper} stroke={accent} strokeWidth={2} />
            ))}
          </g>
        ))}
      {lot && (
        <rect
          x={lot.x}
          y={lot.y}
          width={lot.w}
          height={lot.h}
          stroke={accent}
          strokeWidth={2}
          strokeDasharray="6 4"
          fill={accent}
          fillOpacity=".05"
        />
      )}
      {d.blocks.map((b) => {
        const [dx, dy] = gesture?.block?.id === b.id ? gesture.offset : [0, 0]
        const locked = locks.includes(b.id)
        const interactive = touring ? b.id === "diner" : !!onSelect
        return (
          <g
            key={b.id}
            data-parcel={b.id}
            transform={`translate(${b.x + dx} ${b.y + dy})`}
            role={interactive ? "button" : undefined}
            tabIndex={interactive ? 0 : undefined}
            aria-label={"Map · " + lotName(b) + (locked ? " · Locked" : "")}
            aria-pressed={onSelect && !touring ? selected === b.id : undefined}
            onFocus={() => !touring && onSelect?.(b.id)}
            className={interactive ? (locked || touring ? "cursor-pointer" : "cursor-grab active:cursor-grabbing") : ""}
            onKeyDown={(e) => {
              if (!interactive) return
              if (e.key === "Enter" || e.key === " ") {
                e.preventDefault()
                onSelect?.(b.id)
                if ((touring || e.key === "Enter") && b.id === "diner" && !e.repeat) onEnter?.()
              }
              if (e.key.startsWith("Arrow")) {
                e.preventDefault()
                onEdit?.(
                  b.id,
                  b.x + 5 * (Number(e.key === "ArrowRight") - Number(e.key === "ArrowLeft")),
                  b.y + 5 * (Number(e.key === "ArrowDown") - Number(e.key === "ArrowUp")),
                )
              }
            }}
            onClick={touring && b.id === "diner" ? onEnter : undefined}
            onDoubleClick={!touring && b.id === "diner" ? onEnter : undefined}
          >
            <title>{lotName(b)}</title>
            {selected === b.id && (
              <rect
                x={-4}
                y={-4}
                width={b.w + 8}
                height={b.h + 8}
                rx={6}
                stroke={accent}
                strokeWidth={3}
                fill="transparent"
              />
            )}
            <Lot block={b} small={!!small} />
            {!small && locked && <LockKeyhole color={water} x={4} y={15} width={17} height={17} />}
            {!small && marked === b.id && (
              <MapPin x={b.w - 24} y={12} color={pink} fill={paper} width={26} height={26} />
            )}
          </g>
        )
      })}
      {!small && (
        <>
          <g fill={water} fontSize={13} fontWeight={560}>
            {author && <LockKeyhole x={780} y={221} width={15} height={15} color={water} />}
            <text x={800} y={234}>
              East bridge
            </text>
            {author && <LockKeyhole x={105} y={249} width={15} height={15} color={water} />}
            <text x={125} y={262}>
              Hand street
            </text>
          </g>
          <text
            x={861}
            y={138}
            transform="rotate(-90 861 138)"
            textAnchor="middle"
            fontSize={13}
            letterSpacing="4"
            fill={water}
            opacity=".83"
          >
            TIDAL SOUND
          </text>
          <g transform="translate(838 498)" fill={ink}>
            <path d="M0 -24 L-7 -6 L0 -9 L7 -6Z" />
            <text x={0} textAnchor="middle" y={9} fontSize={12}>
              N
            </text>
          </g>
          <path d="M780 535v5h100v-5" stroke={ink} strokeWidth={2} fill="none" />
          <text x={830} y={532} fontSize={12} textAnchor="middle" fill={ink}>
            100 m
          </text>
          {preview && (
            <path d={path(d.shore.slice(6))} stroke={accent} strokeWidth={5} fill="none" strokeDasharray="8 4" />
          )}
        </>
      )}
    </svg>
  )
}
