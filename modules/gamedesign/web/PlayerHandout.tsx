import { useLayoutEffect, useRef } from "react"
import { ArrowLeft, Download, FileJson, Users } from "lucide-react"
import { Button } from "@/components/ui/button"
import { ViewHeader } from "@/components/ui/view-header"
import { DistrictMap } from "./DistrictMap"
import { Plan } from "./plan"
import type { PlayerPack } from "./linked"

export function download(name: string, contents: string, mime = "application/json") {
  const url = URL.createObjectURL(new Blob([contents], { type: mime }))
  const link = document.createElement("a")
  link.href = url
  link.download = name
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 30000)
}

// Export only the two public vector drawings. Build all prose from text nodes,
// never by interpolating author input into HTML or serializing the editor.
function handout(player: PlayerPack, canvas: HTMLElement) {
  const file = document.implementation.createHTMLDocument(player.place.title)
  file.documentElement.lang = "en"
  const charset = file.createElement("meta")
  charset.setAttribute("charset", "utf-8")
  file.head.prepend(charset)
  const policy = file.createElement("meta")
  policy.httpEquiv = "Content-Security-Policy"
  policy.content = "default-src 'none'; style-src 'unsafe-inline'; base-uri 'none'; form-action 'none'"
  const viewport = file.createElement("meta")
  viewport.name = "viewport"
  viewport.content = "width=device-width, initial-scale=1"
  const style = file.createElement("style")
  style.textContent = `
 body {margin:4vw auto;padding:0 4vw;max-width:1100px;background:var(--desk);color:var(--foreground);font:16px/1.6 system-ui,sans-serif;overflow-wrap:anywhere}
 h1{line-height:1.25;margin:.25em 0} p{white-space:pre-wrap;max-width:72ch} h2{font-size:16px;color:var(--primary)}
 section{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(420px,100%),1fr));gap:1rem}
 figure{margin:0;break-inside:avoid} figure>svg{display:block;width:100%;height:auto} .type-chrome{font-size:13px}
 @media print{body{print-color-adjust:exact}}
 `
  file.head.append(policy, viewport, style)
  const palette = getComputedStyle(canvas)
  for (const token of [
    "desk",
    "card",
    "foreground",
    "muted-foreground",
    "border-raised",
    "link",
    "primary",
    "success",
    "attention",
    "chart-2",
    "chart-3",
  ]) {
    const key = "--" + token
    const value = palette.getPropertyValue(key).trim()
    if (CSS.supports("color", value)) file.documentElement.style.setProperty(key, value)
  }
  function heading(tag: string, copy: string) {
    const element = file.createElement(tag)
    element.textContent = copy
    return element
  }
  file.body.append(
    heading("h2", "Waterfront · Night diner"),
    heading("h1", player.place.title),
    heading("p", player.place.description),
  )
  const section = file.createElement("section")
  canvas.querySelectorAll("figure > div > svg").forEach((svg, i) => {
    const figure = file.createElement("figure")
    figure.append(heading("h2", i ? "Inside the diner" : "From the ferry"), file.importNode(svg, true))
    section.append(figure)
  })
  file.body.append(section)
  download("waterfront-handout.html", "<!doctype html>\n" + file.documentElement.outerHTML, "text/html;charset=utf-8")
}

export function PlayerHandout({ player, onBack }: { player: PlayerPack; onBack: () => void }) {
  const page = useRef<HTMLElement>(null)
  const back = useRef<HTMLButtonElement>(null)
  useLayoutEffect(() => back.current?.focus({ preventScroll: true }), [])
  return (
    <section
      className="flex min-h-0 flex-1 flex-col"
      aria-label="Player handout"
      onKeyDown={(e) => {
        if (e.key === "Escape") {
          e.stopPropagation()
          e.preventDefault()
          onBack()
        }
      }}
    >
      <ViewHeader compact title="Player view" icon={<Users />}>
        <Button ref={back} size="sm" variant="bar" onClick={onBack}>
          <ArrowLeft />
          Author view
        </Button>
        <Button
          size="sm"
          variant="bar"
          onClick={() => download("waterfront-player.json", JSON.stringify(player, null, 2) + "\n")}
        >
          <FileJson />
          Player JSON
        </Button>
        <Button size="sm" onClick={() => page.current && handout(player, page.current)}>
          <Download />
          Download handout
        </Button>
      </ViewHeader>
      <div className="min-h-0 flex-1 overflow-y-auto bg-desk">
        <article ref={page} className="mx-auto max-w-6xl space-y-6 p-6">
          <header className="space-y-3">
            <p className="type-eyebrow text-primary">Waterfront · Night diner</p>
            <h1 className="break-words type-heading">{player.place.title}</h1>
            <p className="max-w-2xl whitespace-pre-wrap break-words type-reading text-muted-foreground">
              {player.place.description}
            </p>
          </header>
          <div className="grid grid-cols-[repeat(auto-fit,minmax(min(26rem,100%),1fr))] gap-4">
            <figure className="space-y-2">
              <figcaption className="type-title font-semibold">From the ferry</figcaption>
              <div className="aspect-[1.5] overflow-hidden rounded-lg border border-border bg-well p-2">
                <DistrictMap district={player.district} access />
              </div>
            </figure>
            <figure className="space-y-2">
              <figcaption className="type-title font-semibold">Inside the diner</figcaption>
              <div className="aspect-[1.5] overflow-hidden rounded-lg border border-border bg-well p-2">
                <Plan pack={player.room} access={false} />
              </div>
            </figure>
          </div>
        </article>
      </div>
    </section>
  )
}
