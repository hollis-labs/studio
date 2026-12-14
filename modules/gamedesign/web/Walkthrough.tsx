import { useEffect, useLayoutEffect, useRef, useState } from "react"
import { BookOpen, ArrowLeft, DoorOpen, Footprints, LockKeyhole, Map, Minus, Plus, Scan, X } from "lucide-react"
import { Button } from "@/components/ui/button"
import { IconButton } from "@/components/ui/icon-button"
import { ViewHeader } from "@/components/ui/view-header"
import { DistrictMap } from "./DistrictMap"
import { variantNames, type District } from "./districtModel"
import { home, label, Plan, type Camera, type Pack, type Piece } from "./plan"
import seaGlass from "./harbor/sea-glass.png"
import rose from "./harbor/rose.png"

// The two local harbor-v1 proofs include furniture. A revision number alone
// cannot distinguish two edits forked from the same layout.
import { proofId } from "./selection"
const treatments = { "Sea glass": seaGlass, Rose: rose, Blueprint: undefined }
type Treatment = keyof typeof treatments
const roomFit = { ...home, y: -12 }

type Props = {
  district: District
  room: Pack
  initialCamera: Camera
  width: number
  onReport: (source: District | Pack, id: string) => void
  suspended: boolean
  linked: boolean
  different: boolean
  onPlace: () => void
  onClose: () => void
}

export function Walkthrough({
  district,
  room,
  initialCamera,
  width,
  onReport,
  onClose,
  onPlace,
  suspended,
  linked,
  different,
}: Props) {
  const place = variantNames[district.variant]
  const diner = room.objects[0].title
  const hasProof = room.proposal.id === proofId
  const [inside, setInside] = useState(false)
  const [outsideCamera, panOutside] = useState(initialCamera)
  const [insideCamera, panInside] = useState(roomFit)
  const [route, setRoute] = useState(true)
  const [chosen, choose] = useState<Piece>()
  const [treatment, setTreatment] = useState<Treatment>(hasProof ? "Sea glass" : "Blueprint")
  const trigger = useRef<HTMLButtonElement>(null)
  const placeTrigger = useRef<HTMLButtonElement>(null)
  const wasSuspended = useRef(false)
  const previousRoom = useRef(room.proposal.id)
  const stage = useRef<HTMLDivElement>(null)
  const viaMap = useRef(false)
  const camera = inside ? insideCamera : outsideCamera
  const pan = inside ? panInside : panOutside
  const zoom = (factor: number) => pan({ ...camera, zoom: Math.min(4, Math.max(0.6, camera.zoom * factor)) })
  const narrow = width < 700
  const locked = chosen && room.proposal.protectedIds.includes(chosen.id)
  const leave = () => setInside(false)
  useEffect(() => {
    if (suspended) return
    if (previousRoom.current !== room.proposal.id) {
      previousRoom.current = room.proposal.id
      choose(undefined)
      setTreatment(hasProof ? "Sea glass" : "Blueprint")
      panInside(roomFit)
    }
    if (inside) onReport(room, chosen?.id ?? "room")
    else onReport(district, "diner")
  }, [inside, room, chosen, district, onReport, suspended, hasProof])
  useLayoutEffect(() => {
    if (suspended) {
      wasSuspended.current = true
      return
    }
    if (wasSuspended.current) {
      wasSuspended.current = false
      placeTrigger.current?.focus({ preventScroll: true })
      return
    }
    const mapDoor = !inside && viaMap.current && stage.current?.querySelector<SVGGElement>('[data-parcel="diner"]')
    const focus = mapDoor || trigger.current
    focus?.focus({ preventScroll: true })
  }, [inside, suspended])
  if (suspended) return null

  return (
    <section
      aria-label="District walkthrough"
      className="flex min-h-0 flex-1 flex-col bg-desk"
      onKeyDown={(e) => {
        if (e.key !== "Escape" || e.defaultPrevented) return
        e.stopPropagation()
        e.preventDefault()
        if (!e.repeat) {
          if (inside) leave()
          else onClose()
        }
      }}
    >
      <ViewHeader
        compact
        title={inside ? diner : place}
        icon={inside ? <DoorOpen /> : <Map />}
        summary={narrow ? undefined : "Author walkthrough · Read only"}
      >
        <Button
          ref={trigger}
          size="sm"
          onClick={() => {
            if (inside) leave()
            else {
              viaMap.current = false
              setInside(true)
            }
          }}
        >
          {inside ? <ArrowLeft /> : <DoorOpen />}
          {inside ? "Back to " + place : "Enter " + diner}
        </Button>
        <Button ref={placeTrigger} size="sm" variant="bar" onClick={onPlace}>
          <BookOpen />
          Place
        </Button>
        <IconButton label="Close walkthrough" icon={<X />} onClick={onClose} />
      </ViewHeader>
      <div className="flex flex-wrap items-center gap-1 border-b border-border bg-card px-2 py-1.5">
        {inside ? (
          hasProof ? (
            (Object.keys(treatments) as Treatment[]).map((mode) => (
              <Button
                key={mode}
                size="sm"
                variant="bar"
                data-on={mode === treatment}
                aria-pressed={mode === treatment}
                onClick={() => setTreatment(mode)}
              >
                {mode}
              </Button>
            ))
          ) : (
            <span className="type-chrome text-muted-foreground">Blueprint · No art for this revision</span>
          )
        ) : (
          <Button size="sm" variant="bar" data-on={route} aria-pressed={route} onClick={() => setRoute(!route)}>
            <Footprints /> Route
          </Button>
        )}
        <div className="ml-auto flex items-center gap-1">
          <IconButton label="Zoom out" icon={<Minus />} disabled={camera.zoom <= 0.6} onClick={() => zoom(0.8)} />
          <span className="type-label text-muted-foreground tabular-nums">{Math.round(camera.zoom * 100)}%</span>
          <IconButton label="Zoom in" icon={<Plus />} disabled={camera.zoom >= 4} onClick={() => zoom(1.25)} />
          <IconButton label="Fit plan" icon={<Scan />} onClick={() => pan(inside ? roomFit : home)} />
        </div>
      </div>
      <div
        ref={stage}
        tabIndex={-1}
        className="min-h-0 flex-1 overflow-hidden"
        onPointerDownCapture={(e) => {
          // Keep Escape in this window when dragging the canvas background.
          if (e.button !== 0 || (e.target as Element).closest('[role="button"]')) return
          e.preventDefault()
          e.currentTarget.focus({ preventScroll: true })
        }}
      >
        {inside ? (
          <Plan
            pack={room}
            camera={insideCamera}
            onCamera={panInside}
            blue={treatment === "Blueprint"}
            artwork={hasProof ? treatments[treatment] : undefined}
            onExit={leave}
            access={treatment === "Blueprint"}
            selected={chosen?.id}
            onChoose={choose}
          />
        ) : (
          <DistrictMap
            district={district}
            camera={outsideCamera}
            onCamera={panOutside}
            touring
            access={route}
            selected="diner"
            onEnter={() => {
              viaMap.current = true
              setInside(true)
            }}
          />
        )}
      </div>
      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-card px-3 py-2 type-chrome">
        <span className="flex items-center gap-2" role="status">
          {inside ? (
            chosen ? (
              <>
                {locked && <LockKeyhole className="size-3.5 text-primary" />}
                {label(chosen.type)} · {chosen.id} · {chosen.x}, {chosen.y} m{locked && " · Locked"}
              </>
            ) : (
              "Select a furnishing or leave through the south door."
            )
          ) : (
            "Choose the night diner to enter. Drag to pan."
          )}
        </span>
        <span className="text-muted-foreground">
          {different ? "Linked room · Editor differs · " : linked ? "Linked · " : ""}
          {place} r{district.revision} → {diner} r{room.proposal.revision}
        </span>
      </div>
    </section>
  )
}
