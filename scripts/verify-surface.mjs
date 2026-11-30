#!/usr/bin/env node
// Check release coherence before the registry tool compares every copy with upstream.
import { execFileSync } from "node:child_process"
import { readFileSync } from "node:fs"
import { createRequire } from "node:module"
import { dirname, join, resolve } from "node:path"
import { pathToFileURL } from "node:url"

const registry = "https://raw.githubusercontent.com/hollis-labs/surface/{ref}/registry/r/{name}.json"
const prefix = "@hollis-labs/surface-"
export function checkPins(pkg, npmLock, uiLock, goMod, page, requiredItems) {
  const version = pkg.dependencies?.[`${prefix}page`]
  if (!/^\d+\.\d+\.\d+(?:-[\w.-]+)?$/.test(version ?? "")) throw new Error("surface-page must use an exact released version")
  const wanted = `v${version}`
  if (uiLock.registry !== registry || uiLock.ref !== wanted) throw new Error(`ui.lock.json must use the upstream Surface registry at ${wanted}`)
  if (uiLock.uiDir !== "web/src/components/ui" || (Object.hasOwn(uiLock, "themeDir") && uiLock.themeDir !== "web/src/components")) throw new Error("unexpected component/theme destination in ui.lock.json")
  const themeFiles = Object.keys(uiLock.items?.theme?.files ?? {})
  if (themeFiles.length !== 1 || themeFiles[0] !== "web/src/components/surface.css") throw new Error("theme must lock the actual imported web/src/components/surface.css")
  // A require line is not the selected code when a replace directive overrides it.
  const goSource = goMod.replace(/\/\/[^\n]*/g, "")
  for (const replacement of goSource.matchAll(/\breplace\s*(\([\s\S]*?\)|[^\n]+)/g)) {
    if (/(?:^|[\n(])\s*github\.com\/hollis-labs\/surface(?:\s|$)/.test(replacement[1])) throw new Error("go.mod must not replace the pinned Surface release")
  }
  const goVersion = goMod.match(/^\s*github\.com\/hollis-labs\/surface\s+(v[^\s]+)\s*(?:\/\/.*)?$/m)?.[1]
  if (goVersion !== wanted) throw new Error(`go.mod Surface ${goVersion ?? "missing"} differs from ${wanted}`)
  const direct = { ...pkg.dependencies, ...pkg.devDependencies }
  if (direct[`${prefix}ui`] !== version) throw new Error(`surface-ui must be pinned to ${version}`)
  for (const [name, pin] of Object.entries(direct)) {
    if (!name.startsWith(prefix)) continue
    const rootPin = { ...npmLock.packages?.[""]?.dependencies, ...npmLock.packages?.[""]?.devDependencies }[name]
    if (rootPin !== pin) throw new Error(`package-lock.json root declaration differs for ${name}`)
    if (pin !== version) throw new Error(`${name} must be pinned to ${version}, got ${pin}`)
    if (npmLock.packages?.[`node_modules/${name}`]?.version !== version) throw new Error(`package-lock.json has a stale ${name}`)
  }
  for (const [path, entry] of Object.entries(npmLock.packages ?? {})) {
    if (path.includes(`node_modules/${prefix}`) && entry.version !== version) throw new Error(`${path} has mixed Surface version ${entry.version}`)
  }
  if (page.version !== version) throw new Error("installed surface-page is stale; run npm ci")
  for (const name of ["theme", ...requiredItems]) {
    const item = name.replace(/^@surface\//, "")
    if (!uiLock.items?.[item] || !Object.keys(uiLock.items[item].files ?? {}).length) throw new Error(`ui.lock.json is missing required registry item ${item}`)
  }
  return version
}

function main() {
  const root = resolve(import.meta.dirname, "..")
  const read = (path) => JSON.parse(readFileSync(join(root, path), "utf8"))
  const require = createRequire(join(root, "package.json"))
  const pagePath = require.resolve("@hollis-labs/surface-page/package.json")
  const page = JSON.parse(readFileSync(pagePath, "utf8"))
  if (!page.surface?.registryItems) throw new Error("installed surface-page does not declare its registry items")
  const items = JSON.parse(readFileSync(join(dirname(pagePath), page.surface.registryItems), "utf8"))
  checkPins(read("package.json"), read("package-lock.json"), read("ui.lock.json"), readFileSync(join(root, "go.mod"), "utf8"), page, items)
  const cli = join(dirname(require.resolve("@hollis-labs/surface-ui/package.json")), "ui.mjs")
  // No local-registry override: a rewritten lock hash cannot bless an edited copy.
  execFileSync(process.execPath, [cli, "verify"], { cwd: root, stdio: "inherit" })
}
if (process.argv[1] && import.meta.url === pathToFileURL(resolve(process.argv[1])).href) {
  try { main() } catch (error) {
    console.error(`Surface copy gate: ${error.message}`)
    process.exitCode = 1
  }
}
