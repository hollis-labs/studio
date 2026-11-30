// Exercise the real verifier against the pinned upstream release in disposable copies.
import assert from "node:assert/strict"
import { spawnSync } from "node:child_process"
import { createHash } from "node:crypto"
import { cpSync, mkdirSync, mkdtempSync, readFileSync, rmSync, symlinkSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { join, resolve } from "node:path"
const root = resolve(import.meta.dirname, "..")
const dir = mkdtempSync(join(tmpdir(), "surface-copy-gate-"))
const read = (p) => readFileSync(join(dir, p), "utf8")
const write = (p, value) => writeFileSync(join(dir, p), value)
function check(name, succeeds, diagnostic) {
  const result = spawnSync(process.execPath, ["scripts/verify-surface.mjs"], { cwd: dir, encoding: "utf8", timeout: 120_000 })
  assert.ifError(result.error)
  const output = result.stdout + result.stderr
  assert.equal(result.status === 0, succeeds, `${name}: ${output}`)
  if (diagnostic) assert.ok(output.includes(diagnostic), `${name}: ${output}`)
  console.log(`PASS ${name}`)
}
try {
  for (const path of ["package.json", "package-lock.json", "ui.lock.json", "go.mod"]) cpSync(join(root, path), join(dir, path))
  mkdirSync(join(dir, "scripts"))
  cpSync(join(root, "scripts/verify-surface.mjs"), join(dir, "scripts/verify-surface.mjs"))
  mkdirSync(join(dir, "web/src"), { recursive: true })
  cpSync(join(root, "web/src/components"), join(dir, "web/src/components"), { recursive: true })
  symlinkSync(join(root, "node_modules"), join(dir, "node_modules"), "junction")
  check("clean pinned release", true)
  const lockedTheme = read("ui.lock.json")
  const decoyLock = JSON.parse(lockedTheme)
  const importedTheme = read("web/src/components/surface.css")
  decoyLock.themeDir = ""
  decoyLock.items.theme.files = { "surface.css": decoyLock.items.theme.files["web/src/components/surface.css"] }
  write("surface.css", importedTheme)
  write("web/src/components/surface.css", "/* stale imported theme */\n")
  write("ui.lock.json", JSON.stringify(decoyLock))
  check("empty themeDir decoy rejected", false, "destination")
  write("ui.lock.json", lockedTheme)
  write("web/src/components/surface.css", importedTheme)
  const goMod = read("go.mod")
  write("go.mod", goMod + "\nreplace github.com/hollis-labs/surface => ../different-surface\n")
  check("Go replacement rejected", false, "must not replace")
  write("go.mod", goMod)
  const originalNpmLock = read("package-lock.json")
  const npmLock = JSON.parse(originalNpmLock)
  npmLock.packages[""].dependencies["@hollis-labs/surface-page"] = "0.0.1"
  write("package-lock.json", JSON.stringify(npmLock))
  check("npm root declaration mismatch rejected", false, "root declaration")
  write("package-lock.json", originalNpmLock)
  const component = "web/src/components/ui/button.tsx"
  const original = read(component)
  write(component, original + "\n// edited copy\n")
  check("component edit rejected", false, "edited in place")
  const locked = read("ui.lock.json")
  const lock = JSON.parse(locked)
  lock.items.button.files[component] = createHash("sha256").update(read(component)).digest("hex")
  write("ui.lock.json", JSON.stringify(lock))
  check("rewritten local hash rejected against upstream", false, "behind the registry")
  write(component, original)
  write("ui.lock.json", locked)
  const themePath = "web/src/components/surface.css"
  const theme = read(themePath)
  write(themePath, "/* stale theme */\n")
  check("stale theme rejected", false, "edited in place")
  write(themePath, theme)
  const pkg = JSON.parse(read("package.json"))
  pkg.dependencies["@hollis-labs/surface-page"] = "999.0.0"
  write("package.json", JSON.stringify(pkg))
  check("package update without copy refresh rejected", false, "ui.lock.json must use")
} finally {
  rmSync(dir, { recursive: true, force: true })
}
