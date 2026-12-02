#!/usr/bin/env node
// Prove an app-owned extension in a disposable copy using this app's released tool.
// This builds code only: no app, model, provider, or external agent is started.
import assert from "node:assert/strict"
import { createHash } from "node:crypto"
import { spawnSync } from "node:child_process"
import { chmodSync, copyFileSync, existsSync, lstatSync, mkdirSync, mkdtempSync, readFileSync, readdirSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { dirname, join, resolve } from "node:path"

const source = resolve(import.meta.dirname, "..")
const scratch = mkdtempSync(join(tmpdir(), "studio-owned-module-"))
const app = join(scratch, "app")
const path = process.env.PATH
const directories = ["home", "config", "data", "cache", "state", "runtime", "agents", "tmp", "app"]
for (const dir of directories) mkdirSync(join(scratch, dir), { recursive: true })
chmodSync(join(scratch, "runtime"), 0o700)
// Overrides may refer to disposable artifact caches prepared by the calling harness.
// Neither source checkout dependencies nor installed user configuration are copied.
const env = {
  PATH: path,
  HOME: join(scratch, "home"),
  XDG_CONFIG_HOME: join(scratch, "config"),
  XDG_DATA_HOME: join(scratch, "data"),
  XDG_CACHE_HOME: join(scratch, "cache"),
  XDG_STATE_HOME: join(scratch, "state"),
  XDG_RUNTIME_DIR: join(scratch, "runtime"),
  TMPDIR: join(scratch, "tmp"),
  STUDIO_DATA_DIR: join(scratch, "data/studio"),
  MANIFOLD_DATA_DIR: join(scratch, "data/manifold"),
  SURFACE_DATA_DIR: join(scratch, "data/surface"),
  SURFACE_AGENT_CONFIG: join(scratch, "config/agent.yaml"),
  SURFACE_AGENTS_DIR: join(scratch, "agents"),
  GOMODCACHE: process.env.STUDIO_PROOF_GOMODCACHE ?? join(scratch, "cache/go-mod"),
  GOCACHE: process.env.STUDIO_PROOF_GOCACHE ?? join(scratch, "cache/go-build"),
  npm_config_cache: join(scratch, "cache/npm"),
  GOENV: "off", GOWORK: "off", GO111MODULE: "on", GOFLAGS: "-mod=readonly",
  GOPRIVATE: "", GONOSUMDB: "", GONOPROXY: "", GOSUMDB: "sum.golang.org",
  GOPROXY: "https://proxy.golang.org,direct",
}
const pinFiles = ["go.mod", "go.sum", "tools/go.mod", "tools/go.sum", "package.json", "package-lock.json", "ui.lock.json"]
const hash = (data) => createHash("sha256").update(data).digest("hex")
const pinHashes = () => Object.fromEntries(pinFiles.map((name) => [name, hash(readFileSync(join(app, name)))]))
function write(name, content) {
  mkdirSync(dirname(join(app, name)), { recursive: true })
  writeFileSync(join(app, name), content)
}
function run(command, args, { cwd = app, capture = false, fail = false } = {}) {
  console.log(`proof: ${command} ${args.join(" ")}`)
  const result = spawnSync(command, args, {
    cwd, env, encoding: "utf8", timeout: 15 * 60 * 1000,
    maxBuffer: 64 * 1024 * 1024, stdio: capture ? "pipe" : "inherit",
  })
  if (result.error) throw result.error
  if (!fail && result.status !== 0) {
    if (capture) console.error(result.stdout, result.stderr)
    throw new Error(`${command} exited ${result.status}`)
  }
  return result
}
function treeHash(root) {
  const digest = createHash("sha256")
  function visit(rel) {
    for (const entry of readdirSync(join(root, rel), { withFileTypes: true }).sort((a, b) => a.name.localeCompare(b.name))) {
      const child = join(rel, entry.name)
      if (entry.isDirectory()) visit(child)
      else {
        assert(entry.isFile(), `producer source is not a regular file: ${child}`)
        digest.update(child).update("\0").update(readFileSync(join(root, child))).update("\0")
      }
    }
  }
  visit("")
  return digest.digest("hex")
}
const manifold = ["tool", "-modfile=tools/go.mod", "manifold"]
const manifest = "cmd/studio/manifold.yaml"
try {
  // Copy only Git-visible source inputs, including the uncommitted adoption under review.
  const files = spawnSync("git", ["ls-files", "--cached", "--others", "--exclude-standard", "-z"], {
    cwd: source, encoding: "utf8", env: { PATH: path },
  })
  assert.equal(files.status, 0, files.stderr)
  const roots = new Set(["agent", "cmd", "modules", "scripts", "tools", "web"])
  const rootFiles = new Set([...pinFiles, "tsconfig.json", "Makefile", ".gitignore", "deploy.yaml"])
  for (const name of new Set(files.stdout.split("\0").filter(Boolean))) {
    if (!roots.has(name.split("/")[0]) && !rootFiles.has(name)) continue
    if (name.includes("/webui/dist/") || name === "web/src/generated/surface-modules.css") continue
    const full = join(source, name)
    if (!existsSync(full)) continue // deleted tracked files are not part of the proposed app
    assert(lstatSync(full).isFile(), `source input is not a regular file: ${name}`)
    mkdirSync(dirname(join(app, name)), { recursive: true })
    copyFileSync(full, join(app, name))
  }
  write("cmd/studio/webui/dist/.gitkeep", "")
  const pins = pinHashes()
  assert.match(readFileSync(join(app, "tools/go.mod"), "utf8"), /github\.com\/hollis-labs\/manifold v\d+\.\d+\.\d+/)
  run("go", ["mod", "download"])
  run("go", ["mod", "download"], { cwd: join(app, "tools") })
  const producerModules = [
    ["github.com/hollis-labs/surface", app],
    ["github.com/hollis-labs/manifold-modules", app],
    ["github.com/hollis-labs/manifold", join(app, "tools")],
  ].map(([name, cwd]) => {
    const selected = JSON.parse(run("go", ["list", "-m", "-json", name], { cwd, capture: true }).stdout)
    assert(!selected.Replace, `${name} must be the published source`)
    assert(selected.Dir.startsWith(`${env.GOMODCACHE}/`), `${name} is outside the isolated module cache`)
    return { name, version: selected.Version, directory: selected.Dir, sha256: treeHash(selected.Dir) }
  })
  run("npm", ["ci", "--no-audit", "--no-fund"])
  run("go", [...manifold, "generate", "-f", manifest])
  run("node", ["scripts/bench-catalogue.mjs"])
  run("npm", ["run", "typecheck"])
  run("npm", ["run", "build"])
  run("go", ["build", "-buildvcs=false", "-o", join(scratch, "baseline"), "./cmd/studio"])
  assert.deepEqual(pinHashes(), pins, "baseline build changed dependency or registry pins")

  write("modules/adoptionprobe/probe.go", `package adoptionprobe
import "github.com/hollis-labs/surface/module"
func init() { module.Register(&mod{}) }
type mod struct { module.Base }
func (*mod) Manifest() module.Manifest {
  return module.Manifest{ID: "adoptionprobe", Title: "Adoption probe", Views: []module.View{{
    ID: "adoptionprobe", Title: "Adoption probe", Render: module.Component("adoptionprobe/main"),
  }}}
}
`)
  const goodWeb = `import type { ModuleWeb } from "@hollis-labs/surface-page/sdk"
import { Text } from "@/components/ui/text"
const web: ModuleWeb = { views: { "adoptionprobe/main": () => <Text>STUDIO_APP_OWNED_ADOPTION_PROBE</Text> } }
export default web
`
  write("modules/adoptionprobe/web/index.tsx", goodWeb)
  const original = readFileSync(join(app, manifest), "utf8")
  assert.match(original, /^  add:\s*$/m, "expected explicit app module selection")
  write(manifest, original.replace(/^  add:\s*$/m, "  add:\n    - adoptionprobe"))
  run("go", [...manifold, "generate", "-f", manifest])
  run("go", [...manifold, "check", "-f", manifest])
  run("npm", ["run", "typecheck"])
  run("npm", ["run", "build"])
  run("go", ["build", "-buildvcs=false", "-o", join(scratch, "with-owned-module"), "./cmd/studio"])
  const bundle = join(app, "cmd/studio/webui/dist/assets")
  assert(readdirSync(bundle).some((name) => name.endsWith(".js") && readFileSync(join(bundle, name), "utf8").includes("STUDIO_APP_OWNED_ADOPTION_PROBE")), "owned view did not reach production JavaScript")
  const packages = run("go", ["list", "-buildvcs=false", "-deps", "./cmd/studio"], { capture: true }).stdout.split("\n")
  assert(packages.includes("github.com/hollis-labs/studio/modules/adoptionprobe"), "owned Go module did not reach the binary graph")

  write("modules/adoptionprobe/web/index.tsx", goodWeb.replace("() => <Text>STUDIO_APP_OWNED_ADOPTION_PROBE</Text>", "42"))
  const invalid = run("npm", ["run", "typecheck"], { capture: true, fail: true })
  assert.notEqual(invalid.status, 0, "invalid SDK view passed the production typecheck")
  assert.match(invalid.stdout + invalid.stderr, /TS2322/, "invalid SDK view did not produce the expected assignability error")
  write("modules/adoptionprobe/web/index.tsx", goodWeb)
  console.log("proof: invalid SDK view rejected by TypeScript TS2322")
  assert.deepEqual(pinHashes(), pins, "owned extension changed dependency or registry pins")
  for (const producer of producerModules) assert.equal(treeHash(producer.directory), producer.sha256, `${producer.name} source changed`)
  run("go", ["mod", "verify"])
  run("go", ["mod", "verify"], { cwd: join(app, "tools") })
  console.log(JSON.stringify({ result: "passed", pins, producers: producerModules.map(({ directory, ...entry }) => entry), negativeControl: "TS2322", runtimeStarted: false }, null, 2))
} finally {
  // Go intentionally makes module-cache directories read-only. Restore directory
  // write permission only inside this harness's temporary root before removing it.
  function writableDirectories(dir) {
    chmodSync(dir, 0o700)
    for (const entry of readdirSync(dir, { withFileTypes: true })) {
      if (entry.isDirectory()) writableDirectories(join(dir, entry.name))
    }
  }
  writableDirectories(scratch)
  rmSync(scratch, { recursive: true, force: true })
}
