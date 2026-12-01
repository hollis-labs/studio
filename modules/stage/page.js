// Stage's helper in the recorded page (window.__stage): finds a step's target by its visible
// text, its accessible label or a CSS selector, and draws the recording's overlay (captions, the
// pointer, rings). The overlay is for the recording only: it sits above the app, takes no
// pointer events, and is not part of Studio's interface. Injected by the runner over CDP.
;(() => {
  if (window.__stage) return
  const Z = "2147483647"
  const norm = (s) => String(s ?? "").replace(/\s+/g, " ").trim()
  const low = (s) => norm(s).toLowerCase()
  const INTERACTIVE =
    'button,a[href],[role=button],[role=tab],[role=menuitem],[role=menuitemradio],[role=option],[role=link],[role=checkbox],[role=switch],[role=radio],[role=treeitem],summary,label,input,select,textarea,[tabindex]:not([tabindex="-1"])'

  let root = null
  function overlay() {
    if (root && root.isConnected) return root
    root = document.createElement("div")
    root.id = "__stage_overlay"
    root.setAttribute("aria-hidden", "true")
    root.style.cssText = `position:fixed;inset:0;pointer-events:none;z-index:${Z};`
    const style = document.createElement("style")
    style.textContent = `
      #__stage_overlay .cap{position:fixed;left:50%;bottom:28px;transform:translateX(-50%);max-width:min(88vw,880px);box-sizing:border-box;
        padding:12px 20px;border-radius:12px;background:rgba(15,15,18,.88);color:#fff;font:600 20px/1.35 system-ui,-apple-system,"Segoe UI",sans-serif;
        text-align:center;box-shadow:0 8px 28px rgba(0,0,0,.35);opacity:0;transition:opacity .25s ease}
      @media (max-width:480px){#__stage_overlay .cap{font-size:16px;bottom:20px;padding:10px 14px}}
      #__stage_overlay .cap.on{opacity:1}
      #__stage_overlay .ring{position:fixed;box-sizing:border-box;border:3px solid #f5a524;border-radius:10px;box-shadow:0 0 0 6px rgba(245,165,36,.28);
        animation:__stage_pulse .6s ease-in-out infinite alternate}
      @keyframes __stage_pulse{from{box-shadow:0 0 0 3px rgba(245,165,36,.35)}to{box-shadow:0 0 0 10px rgba(245,165,36,.12)}}
      #__stage_overlay .cursor{position:fixed;left:0;top:0;width:18px;height:18px;margin:-9px 0 0 -9px;border-radius:50%;background:rgba(255,255,255,.92);
        border:2px solid rgba(15,15,18,.85);box-shadow:0 2px 8px rgba(0,0,0,.35);transition:transform .35s cubic-bezier(.3,.7,.4,1),opacity .2s;opacity:0}
      #__stage_overlay .ripple{position:fixed;width:12px;height:12px;margin:-6px 0 0 -6px;border-radius:50%;border:2px solid #f5a524;
        animation:__stage_ripple .5s ease-out forwards}
      @keyframes __stage_ripple{from{transform:scale(1);opacity:1}to{transform:scale(4);opacity:0}}`
    root.append(style)
    ;(document.body || document.documentElement).append(root)
    return root
  }

  function visible(el) {
    if (!el || !el.isConnected || el.closest("#__stage_overlay")) return false
    if (el.closest('[aria-hidden="true"],[inert],[hidden]')) return false
    const r = el.getBoundingClientRect()
    if (r.width < 1 || r.height < 1) return false
    const cs = getComputedStyle(el)
    if (cs.visibility === "hidden" || cs.display === "none" || Number(cs.opacity) === 0) return false
    return true
  }

  // The deepest elements whose text contains t (lower case), skipping the overlay and scripts.
  function deepest(el, t, out) {
    if (!el || el.id === "__stage_overlay" || /^(SCRIPT|STYLE|NOSCRIPT|TEMPLATE)$/.test(el.tagName)) return false
    if (!low(el.textContent).includes(t)) return false
    let found = false
    for (const c of el.children) if (deepest(c, t, out)) found = true
    if (!found) out.push(el)
    return true
  }

  function byText(text) {
    const t = low(text)
    const hits = []
    deepest(document.body, t, hits)
    const scored = []
    for (const el of hits) {
      if (!visible(el)) continue
      const own = norm(el.innerText)
      const rank = own === norm(text) ? 0 : low(own) === t ? 1 : 2
      const act = el.closest(INTERACTIVE)
      const r = el.getBoundingClientRect()
      scored.push({ el, act: act && visible(act) ? act : null, rank, area: r.width * r.height })
    }
    scored.sort((a, b) => a.rank - b.rank || (a.act ? 0 : 1) - (b.act ? 0 : 1) || a.area - b.area)
    return scored
  }

  function byLabel(label) {
    const t = low(label)
    const out = []
    const push = (el, rank) => {
      if (el && visible(el)) out.push({ el, act: el.closest(INTERACTIVE), rank, area: 0 })
    }
    for (const el of document.querySelectorAll("[aria-label],[title],[placeholder],[alt]")) {
      for (const a of ["aria-label", "placeholder", "title", "alt"]) {
        const v = el.getAttribute(a)
        if (v == null) continue
        if (norm(v) === norm(label)) push(el, 0)
        else if (low(v) === t) push(el, 1)
      }
    }
    for (const el of document.querySelectorAll("[aria-labelledby]")) {
      const txt = el
        .getAttribute("aria-labelledby")
        .split(/\s+/)
        .map((id) => document.getElementById(id)?.textContent ?? "")
        .join(" ")
      if (low(txt) === t) push(el, 1)
    }
    for (const l of document.querySelectorAll("label")) {
      if (low(l.textContent) === t) push(l.control || l, 1)
    }
    out.sort((a, b) => a.rank - b.rank)
    return out
  }

  function bySelector(sel) {
    let list
    try {
      list = document.querySelectorAll(sel)
    } catch (e) {
      throw new Error(`not a CSS selector: ${sel}`)
    }
    return [...list].filter(visible).map((el) => ({ el, act: el.closest(INTERACTIVE), rank: 0, area: 0 }))
  }

  function inView(r) {
    return r.top >= 0 && r.left >= 0 && r.bottom <= innerHeight && r.right <= innerWidth
  }

  const box = (r) => ({ x: r.left + r.width / 2, y: r.top + r.height / 2, left: r.left, top: r.top, w: r.width, h: r.height })

  const api = {
    overlay,
    // locate finds the target and keeps it (api.last). It answers {found, x, y (the point to
    // click), ring {left, top, w, h} (what to ring), tag, editable, count}.
    locate(spec) {
      const list = spec.selector ? bySelector(spec.selector) : spec.label ? byLabel(spec.label) : byText(spec.text)
      if (!list.length) return { found: false, count: 0 }
      const hit = list[0]
      const ringEl = hit.act && hit.act !== document.body ? hit.act : hit.el
      if (!spec.noScroll && !inView(ringEl.getBoundingClientRect())) ringEl.scrollIntoView({ block: "center", inline: "center" })
      api.last = hit.el
      api.lastRing = ringEl
      const r = hit.el.getBoundingClientRect()
      const b = box(r)
      // What a click at the point would reach: the target, or something over it.
      const top = document.elementFromPoint(b.x, b.y)
      const reach = !top || top === hit.el || hit.el.contains(top) || top.contains(hit.el) || (hit.act && hit.act.contains(top))
      const covered = reach ? "" : `${top.tagName.toLowerCase()}${top.getAttribute("role") ? `[role=${top.getAttribute("role")}]` : ""} "${norm(top.innerText).slice(0, 40)}"`
      return { found: true, count: list.length, ...b, ring: box(ringEl.getBoundingClientRect()), tag: hit.el.tagName.toLowerCase(), covered }
    },
    hasText(text) {
      return low(document.body?.innerText).includes(low(text))
    },
    // prepareType focuses the kept target and selects what it holds, so typing replaces it.
    prepareType() {
      const el = api.last
      if (!el) return { ok: false, why: "no target" }
      const field = el.matches("input,textarea,[contenteditable]") || el.isContentEditable ? el : el.querySelector("input,textarea,[contenteditable]")
      if (!field) return { ok: false, why: "the target is not a text field" }
      field.focus()
      if (field.select) field.select()
      else document.execCommand("selectAll")
      return { ok: document.activeElement === field || field.contains(document.activeElement) }
    },
    caption(text, ms, id) {
      const o = overlay()
      o.querySelector(".cap")?.remove()
      const c = document.createElement("div")
      c.className = "cap"
      c.dataset.id = String(id)
      c.textContent = text
      o.append(c)
      requestAnimationFrame(() => c.classList.add("on"))
      setTimeout(() => {
        c.classList.remove("on")
        setTimeout(() => c.remove(), 300)
      }, Math.max(0, ms - 250))
      return true
    },
    // ring draws a ring around the kept target for ms, following it if it moves.
    ring(ms) {
      const el = api.lastRing || api.last
      if (!el) return false
      const o = overlay()
      const r = document.createElement("div")
      r.className = "ring"
      o.append(r)
      const end = performance.now() + ms
      const place = () => {
        const b = el.getBoundingClientRect()
        r.style.left = `${b.left - 6}px`
        r.style.top = `${b.top - 6}px`
        r.style.width = `${b.width + 12}px`
        r.style.height = `${b.height + 12}px`
        if (performance.now() < end && el.isConnected) requestAnimationFrame(place)
        else r.remove()
      }
      place()
      return true
    },
    cursor(x, y) {
      const o = overlay()
      let c = o.querySelector(".cursor")
      if (!c) {
        c = document.createElement("div")
        c.className = "cursor"
        c.style.transform = `translate(${innerWidth / 2}px, ${innerHeight * 0.6}px)`
        o.append(c)
        void c.offsetWidth
      }
      c.style.opacity = "1"
      c.style.transform = `translate(${x}px, ${y}px)`
      return true
    },
    ripple(x, y) {
      const o = overlay()
      const r = document.createElement("div")
      r.className = "ripple"
      r.style.left = `${x}px`
      r.style.top = `${y}px`
      o.append(r)
      setTimeout(() => r.remove(), 600)
      return true
    },
    // scroll moves the biggest scrolling area in view to its top or bottom, or the kept target
    // into the middle.
    scroll(to) {
      if (to === "target") {
        if (!api.last) return { ok: false, why: "no target" }
        api.last.scrollIntoView({ block: "center", behavior: "smooth" })
        return { ok: true }
      }
      let best = null
      let bestArea = 0
      for (const el of document.querySelectorAll("*")) {
        if (el.scrollHeight <= el.clientHeight + 4) continue
        const oy = getComputedStyle(el).overflowY
        if (oy !== "auto" && oy !== "scroll") continue
        if (!visible(el)) continue
        const r = el.getBoundingClientRect()
        const a = Math.max(0, Math.min(r.right, innerWidth) - Math.max(r.left, 0)) * Math.max(0, Math.min(r.bottom, innerHeight) - Math.max(r.top, 0))
        if (a > bestArea) {
          best = el
          bestArea = a
        }
      }
      const el = best || document.scrollingElement
      if (!el) return { ok: false, why: "nothing scrolls here" }
      el.scrollTo({ top: to === "top" ? 0 : el.scrollHeight, behavior: "smooth" })
      return { ok: true }
    },
    // windowReady says whether a desk window has drawn (as scripts/e2e-smoke.mjs checks it).
    windowReady(id) {
      const w = document.querySelector(`[data-window="${CSS.escape(id)}"]`)
      if (!w) return false
      const r = w.getBoundingClientRect()
      if (r.width < 1 || r.height < 1) return false
      if (w.innerText.includes("This window failed to draw")) return "failed"
      return Boolean(w.innerText.trim() || w.querySelector("canvas,iframe,svg,input,textarea,img"))
    },
  }
  window.__stage = api
  if (document.body) overlay()
  else addEventListener("DOMContentLoaded", overlay, { once: true })
})()
