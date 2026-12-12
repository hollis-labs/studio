#!/usr/bin/env node
// End-to-end smoke test of the built app (bin/studio) in headless Chrome, over CDP, with no
// Playwright: the approach of Surface's scripts/desk-float.mjs and workbench-responsive.mjs.
//
// Studio runs with sign-in (auth: identity). After /healthz the script bootstraps it as an
// operator would (Substrate's docs/identity.md, offline bootstrap): the owner with `bin/studio
// identity setup` (a random password on stdin), an API key for its own calls with `bin/studio
// identity key create --scope studio.read --scope studio.use --out <temp>/auth/key` (the bearer
// of every /api call below), and a session from POST /api/login, set in Chrome over CDP. Signed
// out, it checks public health/version reads and protected application access, and that the page draws its
// sign-in at 1280 and 390 with no console errors but the allowed ones.
//
// Then, signed in, every view in the menu (the core's and every module's, read from GET /api/app,
// so a new module is covered without editing this file) is opened the way the desk opens one (POST
// /api/desk/actions {type: "open"}) and drawn at 1280x800 and 390x844. A view fails on an uncaught
// page error or a console error (except the allowed failed requests, ALLOWED_FAILS), on a window
// that did not draw, and at 390 on a document that scrolls sideways. Then Studio's own checks: one
// specimen page, the Create estimate line, /api/version, Stage's examples and step checks,
// plus recovery of a stopped disposable fixture into a separate data root and HOME.
//
// Safe anywhere: the app runs with a throwaway HOME, STUDIO_DATA_DIR and XDG dirs, on a free
// port, with only an explicit allowlist of process environment variables inherited, so the installed
// config (~/.config/studio) is never read. Every suite endpoint points at http://127.0.0.1:1
// (nothing listens), so nothing can be generated or spent. The one exception: for the Create
// check, create.design_url (free reads only: create refuses any other tool) points at a fake
// design suite in this process, which answers design_providers and fails the run on any other
// tool. For the Projects Kit check only, media.design_url points at a second fake design suite
// that answers the free Kit reads (design_kit_list, design_kit_get) and fails the run on any other
// tool; media.audio_url stays dead throughout, so no generation can reach anything. The password and
// the key live only in memory and in the temp dir, which is deleted at the end; neither is printed.
//
// Run after `make build`: `make e2e`, `npm run test:e2e` or `node scripts/e2e-smoke.mjs`.
// --out <dir> keeps screenshots for every view there; otherwise only failures, in a temp dir.
// STUDIO_BIN picks another binary, CHROME another browser.
import { spawn, spawnSync } from "node:child_process"
import { randomBytes } from "node:crypto"
import { cpSync, existsSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, statSync, writeFileSync } from "node:fs"
import { createServer } from "node:http"
import { createServer as createNetServer } from "node:net"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"

const root = resolve(import.meta.dirname, "..")
const bin = process.env.STUDIO_BIN || join(root, "bin/studio")
const chrome = process.env.CHROME || ["/usr/bin/google-chrome", "/usr/bin/google-chrome-stable", "/usr/bin/chromium", "/usr/bin/chromium-browser"].find(existsSync)
const outArg = process.argv.indexOf("--out")
const DEAD = "http://127.0.0.1:1"
const SUITE_URLS = ["media.design_url", "media.audio_url", "create.design_url", "create.audio_url", "assets.design_url", "assets.audio_url"]
// Other endpoints a view would otherwise reach on a developer machine: the chat seat host (its
// default key file is a real token path; chat.url is pointed at a fake seat host below) and the
// Browser's home page (the internet).
const OTHER_SETTINGS = { "chat.url": DEAD, "chat.key_file": "", "browser.home": "" }
// The only failed requests allowed in the console: Surface's probes, which the page handles.
const ALLOWED_FAILS = [
  { path: "/api/identity/profile", status: 401 }, // the signed-out page's "who is here" probe: it then draws the sign-in
  { path: "/api/identity/profile", status: 404 }, // the same probe in an app without sign-in
  { path: "/api/agent/seats", status: 404 }, // the app's own agent seats; 404 in an app with no agent configured (as here)
]
// The disposable owner (a fixed throwaway name; the password is random per run) and the key's scopes.
const OWNER = "e2e"
const KEY_SCOPES = ["studio.read", "studio.use"]
const SPECIMEN = "controls/button-outline"
// The one media Kit the fake Kit suite has (the Projects Kit check).
const FAKE_KIT = { slug: "e2e-kit", version: 3, title: "E2E pixel kit" }
// Known defects outside this repository: reported as "known", not failed. Each names the exact
// console errors it covers; anything else on the view still fails. Remove an entry with its fix.
// (Surface 0.28.0 fixed the one entry this had: the Workflows view's /api/m/surface 404s, surface#102.)
const KNOWN = []
const WIDTHS = [
  { width: 1280, height: 800 },
  { width: 390, height: 844 },
]

if (!chrome) fatal("Chrome is required: install google-chrome or chromium, or set CHROME")
if (!existsSync(bin)) fatal(`Build the app first (make build): ${bin} is missing`)

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))
const temp = mkdtempSync(join(tmpdir(), "studio-e2e-"))
const out = outArg < 0 ? mkdtempSync(join(tmpdir(), "studio-e2e-shots-")) : resolve(process.argv[outArg + 1])
mkdirSync(out, { recursive: true })
const results = [] // {check, width, ok, why}
let app, browser, page, fake, kitFake, seatHost
const seatHostMisses = new Set()
let appLog = ""
let cleaned = false
let shotFn = null // set once the page is open
// A browser/server regression must not leave a development service behind indefinitely.
const deadline = setTimeout(() => {
  console.error("e2e-smoke: exceeded the 15 minute run deadline")
  void cleanup().finally(() => process.exit(1))
}, 15 * 60 * 1000)

async function cleanup() {
  if (cleaned) return
  cleaned = true
  clearTimeout(deadline)
  try {
    await page?.send("Browser.close")
  } catch {}
  page?.close()
  for (const srv of [fake, kitFake, seatHost]) {
    srv?.closeAllConnections?.()
    await new Promise((r) => (srv ? srv.close(() => r()) : r()))
  }
  await stopAll([browser, app])
  try {
    rmSync(temp, { recursive: true, force: true, maxRetries: 10, retryDelay: 100 })
  } catch (err) {
    console.warn(`cleanup: could not remove ${temp}: ${err.code ?? err}`)
  }
}
for (const sig of ["SIGINT", "SIGTERM"])
  process.on(sig, () => {
    console.error(`\n${sig}: stopping`)
    void cleanup().then(() => {
      if (outArg < 0 && !readdirSync(out).length) rmSync(out, { recursive: true, force: true })
      process.exit(1)
    })
  })

try {
  await main()
} catch (err) {
  results.push({ check: "run", width: "", ok: false, status: "FAIL", why: String(err?.message ?? err) })
  console.error(err?.stack ?? err)
  if (appLog) console.error(`\napp log (last 3000 bytes):\n${appLog.slice(-3000)}`)
  await shot("run-error").catch(() => {})
} finally {
  await cleanup()
  report()
}

function runtimeEnv(home, data, addr) {
  // Inherit only process necessities: unknown provider keys, proxy settings and configuration
  // overrides must not reach the app, its CLI, terminal shells or Chrome.
  const env = Object.fromEntries(Object.entries(process.env).filter(([k]) => /^(PATH|LANG|LC_[A-Z_]+|TZ|SYSTEMROOT|WINDIR)$/.test(k)))
  Object.assign(env, {
    HOME: home,
    STUDIO_DATA_DIR: data,
    STUDIO_ADDR: addr,
    XDG_CONFIG_HOME: join(home, ".config"),
    XDG_DATA_HOME: join(home, ".local/share"),
    XDG_CACHE_HOME: join(home, ".cache"),
    XDG_STATE_HOME: join(home, ".local/state"),
    XDG_RUNTIME_DIR: join(home, ".runtime"),
    TMPDIR: join(home, ".tmp"),
    STUDIO_STAGE_DISPOSABLE: "1",
  })
  for (const k of ["XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME", "XDG_RUNTIME_DIR", "TMPDIR"])
    mkdirSync(env[k], { recursive: true, mode: 0o700 })
  return env
}

// The disposable app's environment (as built, and on Linux as the running process has it) carries
// no Warden configuration; its throwaway HOME is the positive control that the process env was read.
function checkNoWardenCredential(env, home) {
  const warden = /^(STUDIO_WARDEN_|WARDENTOKEN)/
  const why = Object.keys(env).filter((k) => warden.test(k)).map((k) => `the app's env has ${k}`)
  let note = "built env only"
  if (process.platform === "linux") {
    const live = readFileSync(`/proc/${app.pid}/environ`, "utf8").split("\0")
    if (!live.includes(`HOME=${home}`)) why.push("the running app's environment has no throwaway HOME (not read?)")
    for (const kv of live.filter((kv) => warden.test(kv))) why.push(`the running app inherited ${kv.split("=")[0]}`)
    note = "checked the running process"
  }
  record("the disposable app has no STUDIO_WARDEN_* (no live Warden credential)", "", why, note)
}

async function startApp(base, env) {
  app = spawn(bin, [], { cwd: temp, env, stdio: ["ignore", "pipe", "pipe"], detached: true })
  for (const s of [app.stdout, app.stderr]) s.on("data", (b) => (appLog = (appLog + b).slice(-200000)))
  const exited = new Promise((r) => app.once("exit", (code, signal) => r({ code, signal })))
  await Promise.race([
    waitFor(`${base}/healthz`, { timeout: 30000 }),
    exited.then((e) => {
      throw new Error(`bin/studio exited before it was healthy (${e.code ?? e.signal})`)
    }),
  ])
}

async function main() {
  const port = await freePort()
  const cdp = await freePort()
  const base = `http://127.0.0.1:${port}`
  const home = join(temp, "home")
  const data = join(temp, "data")
  mkdirSync(home)
  mkdirSync(data)
  // The suites' Warden configuration (STUDIO_WARDEN_URL, STUDIO_WARDEN_CREDENTIAL: a live
  // rotate-on-use parent credential) must never reach a disposable app. Sentinels stand in when
  // this shell has none, so the check below has something to catch; they name nothing real.
  process.env.STUDIO_WARDEN_URL ??= `${DEAD}/warden-sentinel`
  process.env.STUDIO_WARDEN_CREDENTIAL ??= join(temp, "warden-sentinel.token")
  const env = runtimeEnv(home, data, `127.0.0.1:${port}`)
  // The settings go into the app's database before its first start: the assets module syncs
  // both suites as it starts, before a PUT could land (it reached a local suite that way).
  // A fake seat host for the chat module: no seats and no approvals, so the desk's seat and
  // approval reads succeed without a real one (and the real one's token is never read).
  seatHost = createServer((req, res) => {
    const path = new URL(req.url, "http://x").pathname
    const body = req.method === "GET" && { "/seats": { seats: [] }, "/approvals": { approvals: [] }, "/agencies": { agencies: [] } }[path]
    if (!body) seatHostMisses.add(`${req.method} ${path}`)
    res.writeHead(body ? 200 : 404, { "Content-Type": "application/json" }).end(JSON.stringify(body || { code: "fake_seat_host", message: "not in the fake" }))
  })
  await new Promise((r) => seatHost.listen(0, "127.0.0.1", r))
  const want = {
    ...Object.fromEntries(SUITE_URLS.map((k) => [k, `${DEAD}/${k.split(".")[1].replace("_url", "")}-suite`])),
    ...OTHER_SETTINGS,
    "chat.url": `http://127.0.0.1:${seatHost.address().port}`,
  }
  await seedSettings(data, want)
  await startApp(base, env)
  checkNoWardenCredential(env, home)

  // Published build metadata is public; application reads and writes require sign-in.
  {
    const h = await fetch(`${base}/healthz`)
    record("GET /healthz (signed out)", "", h.status === 200 ? [] : [`answered ${h.status}, want 200`], `${h.status}`)
    const v = await fetch(`${base}/api/version`)
    record("GET /api/version without a credential", "", v.status === 200 ? [] : [`answered ${v.status}, want 200`], `${v.status}`)
    for (const [method, path] of [["GET", "/api/app"], ["POST", "/api/version"]]) {
      const r = await fetch(base + path, { method })
      record(`${method} ${path} without a credential`, "", r.status === 401 ? [] : [`answered ${r.status}, want 401`], `${r.status}`)
    }
  }

  // Sign-in, bootstrapped as an operator would (see the header).
  const { key, readKey, session } = await signIn(base, env)
  {
    const headers = { Authorization: `Bearer ${readKey}`, Origin: base, "Content-Type": "application/json" }
    const read = await fetch(`${base}/api/app`, { headers })
    const write = await fetch(`${base}/api/desk/actions`, { method: "POST", headers, body: JSON.stringify({ type: "open", view: "create" }) })
    record("read-only automation scope", "", [
      ...(read.status === 200 ? [] : [`read answered ${read.status}, want 200`]),
      ...(write.status === 403 ? [] : [`write answered ${write.status}, want 403`]),
    ], `read ${read.status}, write ${write.status}`)
  }
  const api = async (path, method = "GET", body) => {
    const r = await fetch(base + path, {
      method,
      headers: { "Content-Type": "application/json", Origin: base, Authorization: `Bearer ${key}` },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
    if (!r.ok) throw new Error(`${method} ${path}: ${r.status} ${(await r.text()).slice(0, 300)}`)
    return r.json()
  }
  const setSetting = (key, value) => api(`/api/settings/${key}`, "PUT", { value })

  // The seeded values took, and the same again through the API (as an owner would set them).
  const settings = await api("/api/settings")
  const keys = new Set(settings.map((s) => s.full_key))
  for (const s of settings)
    if (s.full_key in want && (!s.set || s.value !== want[s.full_key])) throw new Error(`setting ${s.full_key} did not take the seeded value (${JSON.stringify(s.value)})`)
  for (const [k, v] of Object.entries(want)) {
    if (!keys.has(k)) throw new Error(`setting ${k} is not in GET /api/settings; update scripts/e2e-smoke.mjs`)
    await setSetting(k, v)
  }
  const now = Object.fromEntries((await api("/api/settings")).map((s) => [s.full_key, s.value]))
  for (const [k, v] of Object.entries(want)) if (now[k] !== v) throw new Error(`setting ${k} is ${JSON.stringify(now[k])}, not ${JSON.stringify(v)}`)

  // GET /api/version: the page is embedded, and app_modified is what the binary was built with.
  {
    const v = await api("/api/version")
    if (outArg >= 0) writeFileSync(join(out, "version.json"), `${JSON.stringify(v, null, 2)}\n`)
    const built = buildModified(bin)
    const why = []
    if (v.assets_status !== "embedded") why.push(`assets_status ${JSON.stringify(v.assets_status)}, want "embedded"`)
    if (built !== undefined && v.app_modified !== built) why.push(`app_modified ${JSON.stringify(v.app_modified)}, built with ${JSON.stringify(built)}`)
    if (built === undefined && !(v.app_modified === null || typeof v.app_modified === "boolean")) why.push(`app_modified ${JSON.stringify(v.app_modified)}`)
    record("GET /api/version", "", why, `assets ${v.assets_status}, app_modified ${JSON.stringify(v.app_modified)}`)
  }

  // No suite was reached: the assets module's start-up sync found both endpoints dead.
  {
    const st = await api("/api/m/assets/status")
    const list = Array.isArray(st) ? st : (st.suites ?? [])
    const why = list.filter((x) => x.state === "ok" || x.present > 0).map((x) => `the ${x.suite} suite answered (state ${x.state}, ${x.present} assets)`)
    if (!list.length) why.push(`unexpected status ${JSON.stringify(st).slice(0, 200)}`)
    record("no suite reached (assets sync)", "", why, list.map((x) => `${x.suite} ${x.state}`).join(", "))
  }

  const appInfo = await api("/api/app")
  const only = process.env.E2E_VIEWS ? new Set(process.env.E2E_VIEWS.split(",")) : null // for debugging one view
  const views = appInfo.views.filter((v) => v.menu && (!only || only.has(v.id))).sort((a, b) => a.id.localeCompare(b.id))
  if (!views.length) throw new Error("GET /api/app lists no menu views")
  const act = (a) => api("/api/desk/actions", "POST", a)
  const clearDesk = async () => {
    for (const w of (await api("/api/desk")).wins ?? []) await act({ type: "close", id: w.id })
  }

  // The browser.
  browser = spawn(
    chrome,
    [
      "--headless=new",
      "--no-sandbox",
      "--disable-gpu",
      "--disable-dev-shm-usage",
      "--no-first-run",
      "--no-default-browser-check",
      "--disable-background-networking",
      "--disable-extensions",
      "--disable-sync",
      "--remote-debugging-address=127.0.0.1",
      `--remote-debugging-port=${cdp}`,
      `--user-data-dir=${join(temp, "chrome")}`,
      "about:blank",
    ],
    { stdio: "ignore", detached: true, env },
  )
  let errors = []
  const cdpBase = `http://127.0.0.1:${cdp}`
  await waitFor(`${cdpBase}/json/version`, { timeout: 60000 }) // hosted runners can take >10 s
  let pageId = ""
  const handlers = {
    onEvent(method, p) {
      if (method === "Runtime.exceptionThrown") {
        const d = p.exceptionDetails
        errors.push(`uncaught: ${(d.exception?.description ?? d.text ?? "").split("\n")[0]}`)
      } else if (method === "Runtime.consoleAPICalled" && (p.type === "error" || p.type === "assert")) {
        const text = p.args.map((a) => a.value ?? a.description ?? "").join(" ")
        errors.push(`console.error: ${text.split("\n")[0].slice(0, 300)}`)
      } else if (method === "Page.javascriptDialogOpening") {
        // A view that asks before the page is left (unsaved state) would hold navigation.
        void page?.send("Page.handleJavaScriptDialog", { accept: true }).catch(() => {})
      } else if (method === "Log.entryAdded" && p.entry.level === "error") {
        const e = p.entry
        const url = e.url ? new URL(e.url, base) : null
        if (url && ALLOWED_FAILS.some((a) => a.path === url.pathname && e.text.includes(` ${a.status} `))) return
        errors.push(`console: ${e.text.slice(0, 300)}${e.url ? ` (${e.url})` : ""}`)
      }
    },
  }
  const ev = (s) => page.evaluate(s)
  const until = async (s, ms = 15000) => {
    const end = Date.now() + ms
    for (;;) {
      const v = await ev(s).catch(() => undefined)
      if (v) return v
      if (Date.now() > end) return undefined
      await sleep(100)
    }
  }
  const viewport = ({ width, height }) => page.send("Emulation.setDeviceMetricsOverride", { width, height, deviceScaleFactor: 1, mobile: false })
  // Each page gets a new tab, so nothing a view left running (or its errors) carries over. Signed
  // in (signedIn), the session cookie is set before the page loads, so the page never shows its sign-in.
  let signedIn = false
  const go = async (url, size) => {
    if (page) {
      page.close()
      await fetch(`${cdpBase}/json/close/${pageId}`).catch(() => {})
    }
    const t = await (await fetch(`${cdpBase}/json/new?about:blank`, { method: "PUT" })).json()
    pageId = t.id
    page = await openPage(t.webSocketDebuggerUrl, handlers)
    for (const d of ["Page.enable", "Runtime.enable", "Log.enable"]) await page.send(d)
    if (signedIn) {
      const set = await page.send("Network.setCookie", { name: session.name, value: session.value, url: `${base}/`, path: "/", httpOnly: true, sameSite: "Strict" })
      if (set && set.success === false) throw new Error("Chrome did not take the session cookie")
    } else await page.send("Network.clearBrowserCookies")
    await viewport(size)
    errors = []
    await page.send("Page.navigate", { url })
  }
  const responsive = () => Promise.race([ev("1").then(() => true, () => false), sleep(5000).then(() => false)])
  shotFn = async (name) => {
    const r = await page.send("Page.captureScreenshot", { format: "png" })
    writeFileSync(join(out, `${name.replace(/[^\w.-]+/g, "_")}.png`), Buffer.from(r.data, "base64"))
  }

  // Signed out, the page draws its sign-in (and no desk) at both sizes.
  for (const size of WIDTHS) {
    await go(base, size)
    const drew = await until(`(() => {
      if (document.querySelector("[data-layout]")) return "desk"
      const h = [...document.querySelectorAll("h1")].map((e) => e.textContent.trim())
      const pw = document.querySelector("form input[type=password]")
      const user = document.querySelector("form input:not([type=password])")
      const button = [...document.querySelectorAll("form button")].some((b) => /sign in/i.test(b.textContent))
      return h.includes("Sign in") && pw && user && button ? "signin" : false
    })()`)
    await sleep(800) // late errors
    const why = []
    if (drew !== "signin") why.push(drew === "desk" ? "the desk drew without a sign-in" : "no sign-in form (a \"Sign in\" heading, a username, a password and a Sign in button)")
    if (size.width <= 390) {
      const sw = await ev("Math.max(document.documentElement.scrollWidth, document.body.scrollWidth) - innerWidth").catch(() => 0)
      if (sw > 1) why.push(`the page scrolls sideways (${sw}px)`)
    }
    why.push(...new Set(errors))
    const passed = record("sign-in page (signed out)", size.width, why)
    if (!passed || outArg >= 0) await shot(`signin-${size.width}`)
  }
  signedIn = true

  // Every menu view, at both sizes.
  for (const size of WIDTHS) {
    for (const view of views) {
      await clearDesk()
      const win = (await act({ type: "open", view: view.id })).window
      await act({ type: "focus", id: win.id })
      await go(base, size)
      // A window may retitle itself (Files shows the folder): its title as opened, or as the desk has it now.
      let titles = [...new Set([view.title, win.title].filter(Boolean))]
      const state = (final) => `(() => {
        const titles = ${JSON.stringify(titles)}
        const w = document.querySelector(${JSON.stringify(`[data-window="${win.id}"]`)})
        const text = document.body ? document.body.innerText : ""
        if (text.includes("could not be arranged")) return { done: true, why: "the desk could not arrange its windows" }
        if (!w) return { done: false, why: "the window's body is not in the page" }
        const wt = w.innerText
        if (wt.includes("This window failed to draw")) return { done: true, why: "the view threw: " + (w.querySelector("pre")?.textContent ?? "").slice(0, 200) }
        if (wt.includes("was built without the view")) return { done: true, why: "the page was built without this view" }
        const r = w.getBoundingClientRect()
        if (r.width < 1 || r.height < 1) return { done: false, why: "the window is not visible" }
        if (!wt.trim() && !w.querySelector("canvas,iframe,svg,input,textarea,img")) return { done: false, why: "the window is empty" }
        if (!titles.some((t) => text.includes(t))) return { done: false, why: "the window title (" + titles.map((t) => JSON.stringify(t)).join(" or ") + ") is not shown" }
        ${final && size.width <= 390 ? `const sw = Math.max(document.documentElement.scrollWidth, document.body.scrollWidth)
        if (sw > innerWidth + 1) return { done: true, why: "the page scrolls sideways (" + sw + "px wide at " + innerWidth + ")" }` : ""}
        return { done: true, ok: true }
      })()`
      await until(`${state(false)}.done`)
      await sleep(800) // late errors and late boundaries
      const now = (await api("/api/desk")).wins?.find((w) => w.id === win.id)?.title
      if (now && !titles.includes(now)) titles = [...titles, now]
      const s = !(await responsive())
        ? { why: "the page stopped answering (busy for more than 5 s)" }
        : ((await ev(state(true)).catch((e) => ({ why: String(e.message) }))) ?? { why: "no answer from the page" })
      const errs = [...new Set(errors)]
      const known = KNOWN.filter((k) => k.view === view.id && errs.some((e) => k.match.test(e)))
      const why = [...(s.ok ? [] : [s.why]), ...errs.filter((e) => !known.some((k) => k.match.test(e)))]
      if (!record(view.id, size.width, why, "", known.map((k) => k.note)) || outArg >= 0) await shot(`${view.id}-${size.width}`)
    }
  }

  // Studio: one specimen page draws, and in a frame it posts its height.
  {
    const url = `${base}/specimen.html?specimen=${encodeURIComponent(SPECIMEN)}`
    await go(url, WIDTHS[0])
    const drew = await until(`(() => {
      const v = document.querySelector("[data-gallery-specimen-view]")
      if (!v) return false
      if (document.querySelector("[data-gallery-specimen-missing]")) return "missing"
      return v.querySelector("button") ? "ok" : false
    })()`)
    const why = []
    if (drew !== "ok") why.push(drew === "missing" ? `no such specimen ${SPECIMEN}` : "the specimen did not draw")
    const posted = await ev(`new Promise((resolve) => {
      const f = document.createElement("iframe")
      f.style.cssText = "width:600px;height:200px;border:0"
      const t = setTimeout(() => resolve(null), 15000)
      addEventListener("message", (e) => {
        if (e.source !== f.contentWindow || e.data?.source !== "surface-gallery") return
        clearTimeout(t)
        resolve(e.data)
      })
      f.src = ${JSON.stringify(url)}
      document.body.append(f)
    })`)
    if (!posted) why.push("the framed specimen posted no height")
    else if (!(posted.height > 0) || posted.specimen !== SPECIMEN) why.push(`the framed specimen posted ${JSON.stringify(posted)}`)
    await sleep(300)
    why.push(...new Set(errors))
    if (!record(`specimen ${SPECIMEN}`, 1280, why, posted ? `height ${posted.height}` : "") || outArg >= 0) await shot("specimen")
  }

  // Studio: Create shows the estimate line for the default image request. Create's design
  // endpoint is pointed at a fake design suite for this check only (see the header).
  {
    const calls = []
    fake = createServer((req, res) => fakeSuite(req, res, calls))
    await new Promise((r) => fake.listen(0, "127.0.0.1", r))
    await setSetting("create.design_url", `http://127.0.0.1:${fake.address().port}/design-suite`)
    await clearDesk()
    const win = (await act({ type: "open", view: "create" })).window
    await act({ type: "focus", id: win.id })
    await go(base, WIDTHS[0])
    const sel = `document.querySelector(${JSON.stringify(`[data-window="${win.id}"] [aria-live="polite"]`)})`
    const line = await until(`(() => { const t = ${sel}?.innerText.trim(); return t && !t.startsWith("No estimate") && /\\$\\s?\\d/.test(t) ? t : false })()`)
    const why = []
    if (!line) why.push(`no estimate line; shown: ${JSON.stringify((await ev(`${sel}?.innerText ?? null`).catch(() => null)) ?? "(no estimate area)")}`)
    const tools = calls.filter((c) => c.startsWith("tool:")).map((c) => c.slice(5))
    if (!tools.includes("design_providers")) why.push("Create never asked the (fake) design suite for its providers")
    const paid = tools.filter((t) => !["design_providers", "design_models"].includes(t))
    if (paid.length) why.push(`the design suite was asked for ${paid.join(", ")}: only free reads may reach it`)
    why.push(...new Set(errors))
    await setSetting("create.design_url", `${DEAD}/design-suite`)
    if (!record("create estimate line", 1280, why, line ? line.split("\n")[0] : "") || outArg >= 0) await shot("create-estimate")
  }

  // Studio: a project pointed at a media Kit shows the Kit's slug and current version in the
  // Projects view at both sizes. media.design_url is pointed at a fake design suite answering the
  // free Kit reads only (see the header); an unknown Kit is refused when set.
  {
    const calls = []
    kitFake = createServer((req, res) => fakeKitSuite(req, res, calls))
    await new Promise((r) => kitFake.listen(0, "127.0.0.1", r))
    await setSetting("media.design_url", `http://127.0.0.1:${kitFake.address().port}/design-suite`)
    const setup = []
    const project = await api("/api/m/projects/projects", "POST", { name: "Kit proof", description: "A project pointed at a fake Kit" })
    const refused = await fetch(`${base}/api/m/projects/project/${encodeURIComponent(project.slug)}`, {
      method: "POST", headers: { Authorization: `Bearer ${key}`, Origin: base, "Content-Type": "application/json" }, body: JSON.stringify({ kit: "no-such-kit" }),
    })
    if (refused.status !== 422) setup.push(`an unknown Kit was not refused (${refused.status}, want 422)`)
    const set = await api(`/api/m/projects/project/${encodeURIComponent(project.slug)}`, "POST", { kit: FAKE_KIT.slug })
    if (set.kit !== FAKE_KIT.slug) setup.push(`the Kit was not set: ${JSON.stringify(set).slice(0, 200)}`)
    for (const size of WIDTHS) {
      await clearDesk()
      const win = (await act({ type: "open", view: "projects", args: { project: project.slug } })).window
      await act({ type: "focus", id: win.id })
      await go(base, size)
      const sel = `document.querySelector(${JSON.stringify(`[data-window="${win.id}"] [data-kit="${FAKE_KIT.slug}"]`)})`
      const shown = await until(`(() => { const e = ${sel}; return e && e.getAttribute("data-kit-version") === "${FAKE_KIT.version}" ? e.innerText : false })()`)
      await sleep(500)
      const why = [...setup]
      if (!shown) why.push(`no Kit ${FAKE_KIT.slug} v${FAKE_KIT.version} in the project's detail`)
      else for (const want of [FAKE_KIT.slug, `v${FAKE_KIT.version}`, FAKE_KIT.title, "pixel", "crt", "host"]) if (!shown.includes(want)) why.push(`the Kit section does not show ${want}`)
      if (size.width <= 390) {
        const sw = await ev("Math.max(document.documentElement.scrollWidth, document.body.scrollWidth) - innerWidth").catch(() => 0)
        if (sw > 1) why.push(`the page scrolls sideways (${sw}px)`)
      }
      const tools = calls.filter((c) => c.startsWith("tool:")).map((c) => c.slice(5))
      const other = tools.filter((t) => !["design_kit_list", "design_kit_get"].includes(t))
      if (other.length) why.push(`the design suite was asked for ${[...new Set(other)].join(", ")}: only the free Kit reads may reach it`)
      why.push(...new Set(errors))
      if (!record("projects kit", size.width, why, shown ? `${FAKE_KIT.slug} v${FAKE_KIT.version}` : "") || outArg >= 0) await shot(`projects-kit-${size.width}`)
    }
    // Create, with the project current: the Kit's controls show, and the estimate prices the
    // Kit's image defaults (retro-diffusion rd_fast__default, $0.03) rather than Studio's default.
    // The estimate calls only the free Kit read; create.design_url is dead here, so Create shows
    // no providers of its own.
    await api("/api/m/projects/current", "POST", { slug: project.slug })
    for (const size of WIDTHS) {
      await clearDesk()
      const win = (await act({ type: "open", view: "create" })).window
      await act({ type: "focus", id: win.id })
      await go(base, size)
      const w = `document.querySelector(${JSON.stringify(`[data-window="${win.id}"]`)})`
      const line = await until(`(() => { const t = ${w}?.querySelector('[aria-live="polite"]')?.innerText.trim(); return t && /\\$0\\.03/.test(t) ? t : false })()`)
      await sleep(500)
      const text = (await ev(`${w}?.innerText ?? ""`).catch(() => "")) || ""
      const why = []
      if (!text.includes(`Kit ${FAKE_KIT.slug}@${FAKE_KIT.version}`)) why.push(`Create does not show the Kit ${FAKE_KIT.slug}@${FAKE_KIT.version}`)
      if (!/Identity/.test(text) || !/Kit defaults/.test(text)) why.push("Create does not offer the Kit's identity and defaults")
      if (!line) why.push(`the estimate does not price the Kit's default ($0.03); shown: ${JSON.stringify(text.slice(0, 300))}`)
      if (size.width <= 390) {
        const sw = await ev("Math.max(document.documentElement.scrollWidth, document.body.scrollWidth) - innerWidth").catch(() => 0)
        if (sw > 1) why.push(`the page scrolls sideways (${sw}px)`)
      }
      const other = calls.filter((c) => c.startsWith("tool:")).map((c) => c.slice(5)).filter((t) => !["design_kit_list", "design_kit_get"].includes(t))
      if (other.length) why.push(`the design suite was asked for ${[...new Set(other)].join(", ")}: only the free Kit reads may reach it`)
      why.push(...new Set(errors))
      if (!record("create with a kit", size.width, why, line ? String(line).split("\n")[0] : "") || outArg >= 0) await shot(`create-kit-${size.width}`)
    }
    await api("/api/m/projects/current", "POST", { slug: "" })
    await setSetting("media.design_url", `${DEAD}/design-suite`)
  }

  // Studio: Stage lists its two built-in examples, and its validate route passes one and refuses
  // a step that would generate. Nothing is run here (a run starts a browser and a second Studio).
  {
    const why = []
    const list = await api("/api/m/stage/scenarios")
    const titles = (list.examples ?? []).map((e) => e.title)
    for (const t of ["Tour of Create", "Projects on a phone"]) if (!titles.includes(t)) why.push(`no example "${t}" (examples: ${titles.join(", ")})`)
    const ex = list.examples?.[0]
    if (ex) {
      const v = await api("/api/m/stage/validate", "POST", { title: ex.title, width: ex.width, steps: ex.steps })
      if (!v.ok) why.push(`the example "${ex.title}" does not validate: ${JSON.stringify(v.errors).slice(0, 300)}`)
    }
    const bad = await api("/api/m/stage/validate", "POST", { title: "x", steps: [{ op: "api", method: "POST", path: "/api/m/media/run", body: {} }] })
    if (bad.ok || !JSON.stringify(bad.errors).includes("refused")) why.push(`a step reaching /api/m/media/run was not refused: ${JSON.stringify(bad).slice(0, 300)}`)
    record("stage examples and step checks", "", why, `${titles.length} examples`)
  }

  // Recovery proof for this fixture only: stop it, snapshot its stores and files, then restore
  // into a different data root with a fresh HOME. This does not execute the fleet descriptor.
  {
    const project = await api("/api/m/projects/projects", "POST", {
      name: "Disposable restore proof", description: "Created only by the isolated browser harness", tags: ["restore-proof"],
    })
    if (!project.slug) throw new Error("the restore fixture project has no slug")
    await page.send("Browser.close").catch(() => {})
    page.close()
    page = undefined
    shotFn = null
    await stopAll([browser, app])
    browser = undefined
    app = undefined
    const snapshot = join(temp, "snapshot")
    const restoredData = join(temp, "restored-data")
    const restoredHome = join(temp, "restored-home")
    snapshotData(data, snapshot, env)
    cpSync(snapshot, restoredData, { recursive: true, errorOnExist: true, force: false })
    const restoredEnv = runtimeEnv(restoredHome, restoredData, `127.0.0.1:${port}`)
    await startApp(base, restoredEnv)
    checkNoWardenCredential(restoredEnv, restoredHome)
    const readHeaders = { Authorization: `Bearer ${readKey}`, Origin: base, "Content-Type": "application/json" }
    const response = await fetch(`${base}/api/m/projects/project/${encodeURIComponent(project.slug)}`, { headers: readHeaders })
    const restored = await response.json()
    const denied = await fetch(`${base}/api/m/projects/projects`, {
      method: "POST", headers: readHeaders, body: JSON.stringify({ name: "Must remain forbidden" }),
    })
    const owner = await fetch(`${base}/api/identity/profile`, { headers: { Cookie: `${session.name}=${session.value}`, Origin: base } })
    const setup = await (await fetch(`${base}/api/setup`)).json()
    const restoredSettings = Object.fromEntries((await api("/api/settings")).map((s) => [s.full_key, s.value]))
    const why = []
    if (response.status !== 200 || restored.slug !== project.slug || restored.name !== project.name || !restored.tags?.includes("restore-proof"))
      why.push("the restored project is not readable with its original values and read-only key")
    if (denied.status !== 403) why.push(`the restored read key can write (${denied.status}, want 403)`)
    if (owner.status !== 200) why.push(`the original owner session was not restored (${owner.status})`)
    if (setup.setup_required !== false) why.push("the restored app asks for owner setup")
    for (const name of ["media.design_url", "media.audio_url", "chat.url"])
      if (restoredSettings[name] !== want[name]) why.push(`the restored ${name} setting changed`)
    record("stopped-fixture backup and restore", "", why, "project, owner session, API keys/scopes and isolated settings restored")
  }
}

function snapshotData(source, destination, env) {
  // SQLite's backup API captures stores consistently, including any remaining WAL. Other
  // ordinary data files (including identity signing keys) retain their modes. Never follow
  // links out of this throwaway data tree; no installed path or deployment command is read.
  const script = `import pathlib, shutil, sqlite3, sys
source, target = map(pathlib.Path, sys.argv[1:])
target.mkdir(mode=0o700)
for path in source.rglob("*"):
    dest = target / path.relative_to(source)
    if path.is_symlink():
        raise RuntimeError("refusing symlink in disposable backup")
    if path.is_dir():
        dest.mkdir(parents=True, exist_ok=True, mode=0o700)
    elif path.is_file() and not path.name.endswith(("-wal", "-shm")):
        dest.parent.mkdir(parents=True, exist_ok=True, mode=0o700)
        if path.suffix == ".db":
            with sqlite3.connect(path.as_uri() + "?mode=ro", uri=True) as original, sqlite3.connect(dest) as copied:
                original.backup(copied)
                if copied.execute("PRAGMA integrity_check").fetchall() != [("ok",)]:
                    raise RuntimeError("disposable SQLite backup failed integrity check")
            shutil.copymode(path, dest)
        else:
            shutil.copy2(path, dest)
`
  const r = spawnSync("python3", ["-c", script, source, destination], { cwd: temp, env, encoding: "utf8", timeout: 30000, killSignal: "SIGKILL" })
  if (r.status !== 0) throw new Error(`disposable backup failed (${r.status ?? r.error?.code}): ${(r.stderr ?? "").slice(0, 500)}`)
}

// ---- sign-in ----

/**
 * The owner (`bin/studio identity setup`, the password on stdin), the script's API key
 * (`identity key create --out`) and a session from POST /api/login. Same env and data dir as the
 * app. The commands time out rather than hang (a binary without sign-in has no such command).
 * Nothing printed holds the password or the key.
 */
async function signIn(base, env) {
  const password = randomBytes(24).toString("base64url")
  const dir = join(temp, "auth")
  mkdirSync(dir, { mode: 0o700 })
  const cli = (args, input) => {
    const r = spawnSync(bin, args, { cwd: temp, env, input, encoding: "utf8", timeout: 30000, killSignal: "SIGKILL" })
    const said = `${r.stdout ?? ""}${r.stderr ?? ""}`.trim().slice(0, 400)
    if (r.error?.code === "ETIMEDOUT") throw new Error(`bin/studio ${args.slice(0, 2).join(" ")} did not finish in 30 s (a binary without sign-in does not have it): ${said}`)
    if (r.status !== 0) throw new Error(`bin/studio ${args.slice(0, 2).join(" ")} failed (${r.status ?? r.signal ?? r.error}): ${said}`)
  }
  const setup = await (await fetch(`${base}/api/setup`)).json().catch(() => null)
  if (setup?.setup_required !== true) throw new Error(`GET /api/setup answered ${JSON.stringify(setup)}: bin/studio has no sign-in to set up (built before auth: identity?)`)
  cli(["identity", "setup", "--username", OWNER, "--display-name", "E2E owner"], `${password}\n`)
  const keyFile = join(dir, "key")
  cli(["identity", "key", "create", "--name", "e2e-smoke", ...KEY_SCOPES.flatMap((s) => ["--scope", s]), "--out", keyFile])
  const key = readFileSync(keyFile, "utf8").trim()
  if (!key) throw new Error("the key file is empty")
  const readFile = join(dir, "read-key")
  cli(["identity", "key", "create", "--name", "e2e-read", "--scope", "studio.read", "--out", readFile])
  const readKey = readFileSync(readFile, "utf8").trim()
  if (!readKey) throw new Error("the read-only key file is empty")
  for (const path of [keyFile, readFile])
    if ((statSync(path).mode & 0o777) !== 0o600) throw new Error("an automation key file is not mode 0600")
  record("offline owner setup and automation key files", "", [], "fresh owner, mode 0600")
  const r = await fetch(`${base}/api/login`, {
    method: "POST",
    headers: { "Content-Type": "application/json", Origin: base, "X-Requested-With": "XMLHttpRequest" },
    body: JSON.stringify({ username: OWNER, password }),
  })
  if (!r.ok) throw new Error(`POST /api/login answered ${r.status}`)
  const cookie = r.headers.getSetCookie().map((c) => c.split(";")[0]).find((c) => /^[^=]+_session=./.test(c))
  if (!cookie) throw new Error("POST /api/login set no session cookie")
  const at = cookie.indexOf("=")
  return { key, readKey, session: { name: cookie.slice(0, at), value: cookie.slice(at + 1) } }
}

// ---- reporting ----

function record(check, width, why, note = "", known = []) {
  const reasons = why.filter(Boolean)
  const status = reasons.length ? "FAIL" : known.length ? "known" : "pass"
  const detail = reasons.length ? reasons.join("; ") : known.length ? `known defect: ${known.join("; ")}` : note
  results.push({ check, width, ok: reasons.length === 0, status, why: detail })
  console.error(`${status}  ${check}${width ? ` @${width}` : ""}${detail ? `: ${detail}` : ""}`)
  return reasons.length === 0
}

function report() {
  const rows = results.map((r) => [r.check, String(r.width), r.status, r.why ?? ""])
  const head = ["check", "width", "result", "detail"]
  const w = [0, 1, 2].map((i) => Math.max(head[i].length, ...rows.map((r) => r[i].length)))
  const line = (r) => r.map((c, i) => (i < 3 ? c.padEnd(w[i]) : c)).join("  ").trimEnd()
  console.log(`\n${line(head)}\n${w.map((n) => "-".repeat(n)).join("  ")}  ------`)
  for (const r of rows) console.log(line(r))
  const failed = results.filter((r) => !r.ok)
  if (seatHostMisses.size) console.log(`\nthe fake seat host had no answer for: ${[...seatHostMisses].join(", ")}`)
  const known = results.filter((r) => r.status === "known").length
  console.log(`\n${results.length - failed.length - known} passed, ${known} known defects, ${failed.length} failed`)
  const kept = existsSync(out) && readdirSync(out).length > 0
  if (failed.length) {
    process.exitCode = 1
    if (kept) console.log(`screenshots: ${out}`)
  } else if (outArg < 0) rmSync(out, { recursive: true, force: true })
}

async function shot(name) {
  if (shotFn) await shotFn(name).catch(() => {})
}

function fatal(msg) {
  console.error(`e2e-smoke: ${msg}`)
  process.exit(2)
}

/**
 * Write settings into a new data directory's database, as the core's own migration would make
 * it: Surface's core migration 0001 (from the Surface module in go.mod) recorded as applied, then
 * the values. The app applies the rest of its schema on start.
 */
async function seedSettings(dataDir, values) {
  const r = spawnSync("go", ["list", "-m", "-f", "{{.Dir}}", "github.com/hollis-labs/surface"], { cwd: root, encoding: "utf8" })
  if (r.status !== 0) throw new Error(`cannot find the Surface module to seed the settings (go list): ${r.stderr.trim()}`)
  const schema = readFileSync(join(r.stdout.trim(), "core/internal/storage/migrations/0001_core.sql"), "utf8")
  const { DatabaseSync } = await import("node:sqlite")
  const db = new DatabaseSync(join(dataDir, "surface.db"))
  try {
    db.exec(`CREATE TABLE surface_migrations (
      migration_set TEXT NOT NULL, name TEXT NOT NULL, applied_at TEXT NOT NULL DEFAULT (datetime('now')),
      PRIMARY KEY (migration_set, name))`)
    db.exec("BEGIN")
    db.exec(schema)
    db.prepare("INSERT INTO surface_migrations (migration_set, name) VALUES ('core', '0001_core.sql')").run()
    const put = db.prepare("INSERT INTO settings (key, value, updated_at) VALUES (?, ?, datetime('now'))")
    for (const [k, v] of Object.entries(values)) put.run(k, JSON.stringify(v))
    db.exec("COMMIT")
  } finally {
    db.close()
  }
}

/** vcs.modified as the binary was built (go version -m), or undefined if the build has none. */
function buildModified(path) {
  const r = spawnSync("go", ["version", "-m", path], { encoding: "utf8" })
  if (r.status !== 0) return undefined
  const m = r.stdout.match(/\bvcs\.modified=(true|false)\b/)
  return m ? m[1] === "true" : null
}

// ---- a fake design suite: MCP over streamable HTTP, JSON answers, free reads only ----

function fakeSuite(req, res, calls) {
  let body = ""
  req.on("data", (b) => (body += b))
  req.on("end", () => {
    if (req.method !== "POST") return res.writeHead(405).end()
    let msg
    try {
      msg = JSON.parse(body)
    } catch {
      return res.writeHead(400).end()
    }
    calls.push(msg.method === "tools/call" ? `tool:${msg.params?.name}` : msg.method)
    if (msg.id === undefined) return res.writeHead(202).end()
    const answer = (x) => res.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify({ jsonrpc: "2.0", id: msg.id, ...x }))
    if (msg.method === "initialize")
      return answer({ result: { protocolVersion: msg.params?.protocolVersion ?? "2025-06-18", capabilities: { tools: {} }, serverInfo: { name: "fake-design-suite", version: "0" } } })
    if (msg.method === "tools/call" && msg.params?.name === "design_providers") {
      const providers = {
        "retro-diffusion": { available: true, outputs: ["png"], transparency: true, cost_model: "per image" },
        recraft: { available: false, reason: "no key (fake suite)", outputs: ["png", "svg"], transparency: false, cost_model: "per image" },
      }
      return answer({ result: { content: [{ type: "text", text: JSON.stringify({ providers }) }] } })
    }
    if (msg.method === "tools/call") return answer({ result: { isError: true, content: [{ type: "text", text: "the fake suite answers design_providers only" }] } })
    answer({ error: { code: -32601, message: `fake suite: no ${msg.method}` } })
  })
}

// ---- a fake design suite with one media Kit (FAKE_KIT): the free Kit reads only ----

function fakeKitSuite(req, res, calls) {
  let body = ""
  req.on("data", (b) => (body += b))
  req.on("end", () => {
    if (req.method !== "POST") return res.writeHead(405).end()
    let msg
    try {
      msg = JSON.parse(body)
    } catch {
      return res.writeHead(400).end()
    }
    calls.push(msg.method === "tools/call" ? `tool:${msg.params?.name}` : msg.method)
    if (msg.id === undefined) return res.writeHead(202).end()
    const answer = (x) => res.writeHead(200, { "Content-Type": "application/json" }).end(JSON.stringify({ jsonrpc: "2.0", id: msg.id, ...x }))
    const text = (v) => answer({ result: { content: [{ type: "text", text: JSON.stringify(v) }] } })
    if (msg.method === "initialize")
      return answer({ result: { protocolVersion: msg.params?.protocolVersion ?? "2025-06-18", capabilities: { tools: {} }, serverInfo: { name: "fake-kit-suite", version: "0" } } })
    const kit = {
      schema: 1, ...FAKE_KIT, archived: false, image_defaults: { provider: "retro-diffusion", model: "rd_fast__default", size: "128x128" },
      identities: [{ id: "pixel", kind: "mascot", block: "a pixel ghost" }],
      style: { line: "CRT glow", default_variant: "crt", variants: [{ id: "crt", block: "scanlines" }] },
      voice_cast: [{ id: "host", provider: "kokoro", voice: "af_heart" }],
    }
    if (msg.method === "tools/call" && msg.params?.name === "design_kit_list")
      return text({ home: "/kits", kits: [{ slug: kit.slug, version: kit.version, title: kit.title, archived: false, identities: ["pixel"], variants: ["crt"], voice_cast: ["host"] }] })
    if (msg.method === "tools/call" && msg.params?.name === "design_kit_get") {
      const ref = String(msg.params?.arguments?.slug ?? "")
      if (ref.split("@")[0] !== kit.slug) return answer({ result: { isError: true, content: [{ type: "text", text: `unknown kit ${JSON.stringify(ref)}` }] } })
      return text({ ref: `${kit.slug}@${kit.version}`, kit, versions: [1, 2, 3], picks: [] })
    }
    if (msg.method === "tools/call") return answer({ result: { isError: true, content: [{ type: "text", text: "the fake suite answers the Kit reads only" }] } })
    answer({ error: { code: -32601, message: `fake suite: no ${msg.method}` } })
  })
}

// ---- CDP and process helpers (after Surface's scripts/rendered-browser.mjs) ----

function freePort() {
  return new Promise((res, rej) => {
    const s = createNetServer()
    s.on("error", rej)
    s.listen(0, "127.0.0.1", () => {
      const { port } = s.address()
      s.close(() => res(port))
    })
  })
}

async function waitFor(url, { timeout = 10000, ready = () => true } = {}) {
  const end = Date.now() + timeout
  for (;;) {
    try {
      const r = await fetch(url)
      if (r.ok && (await ready(r.clone()))) return r
    } catch {}
    if (Date.now() > end) throw new Error(`timed out waiting for ${url} after ${timeout} ms`)
    await sleep(100)
  }
}

/** Stop each process and its group (Chrome's helpers, the terminal's shells), and wait for it. */
async function stopAll(procs) {
  const signal = (p, sig) => {
    try {
      process.kill(-p.pid, sig)
    } catch {
      try {
        p.kill(sig)
      } catch {}
    }
  }
  await Promise.all(
    procs.filter(Boolean).map(async (p) => {
      if (p.exitCode === null && p.signalCode === null) {
        const done = new Promise((r) => p.once("exit", r))
        signal(p, "SIGTERM")
        if (!(await Promise.race([done.then(() => true), sleep(3000).then(() => false)]))) {
          signal(p, "SIGKILL")
          await done
        }
      }
      signal(p, "SIGKILL")
    }),
  )
}

/** A CDP session on one tab; onEvent(method, params) hears every event. */
async function openPage(wsURL, { onEvent } = {}) {
  const ws = new WebSocket(wsURL)
  await new Promise((res, rej) => {
    ws.onopen = res
    ws.onerror = rej
  })
  let id = 0
  const pending = new Map()
  ws.onmessage = (event) => {
    const m = JSON.parse(event.data)
    if (!m.id) {
      if (m.method) onEvent?.(m.method, m.params)
      return
    }
    const p = pending.get(m.id)
    if (!p) return
    pending.delete(m.id)
    clearTimeout(p.timer)
    m.error ? p.reject(new Error(JSON.stringify(m.error))) : p.resolve(m.result)
  }
  const send = (method, params = {}) =>
    new Promise((res, rej) => {
      const key = ++id
      const timer = setTimeout(() => {
        pending.delete(key)
        rej(new Error(`CDP timed out: ${method}`))
      }, 30000)
      pending.set(key, { resolve: res, reject: rej, timer })
      ws.send(JSON.stringify({ id: key, method, params }))
    })
  const evaluate = async (expression) => {
    const r = await send("Runtime.evaluate", { expression, awaitPromise: true, returnByValue: true })
    if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description || "evaluation failed")
    return r.result.value
  }
  return { send, evaluate, close: () => ws.close() }
}
