// The generated declaration is portable. Resolve it against this app's full readonly Go
// graph at build time; machine paths stay in the ignored TypeScript config and Vite memory.
import { execFileSync } from "node:child_process"
import { copyFileSync, existsSync, mkdtempSync, readFileSync, realpathSync, rmSync, writeFileSync } from "node:fs"
import { tmpdir } from "node:os"
import { dirname, isAbsolute, join, relative, resolve, sep } from "node:path"
import { fileURLToPath } from "node:url"

type Declaration = {
  sources: { module: string; webPrefix: string; catalog?: string }[]
  modules: { id: string; import: string; web?: string }[]
}

// Both typechecking and Vite consume precisely the entries used by generated Go/web code.
export function moduleSources(root: string, declaration: Declaration) {
  const entries: Record<string, { directory: string; path: string }> = {}
  const selected = declaration.modules.filter((m) =>
    declaration.sources.some((s) => m.web === s.webPrefix + m.id && m.import === `${s.module}/modules/${m.id}`),
  )
  if (!selected.length) return entries
  const scratch = mkdtempSync(join(tmpdir(), "manifold-web-graph-"))
  try {
    for (const name of ["go.mod", "go.sum"]) {
      if (existsSync(join(root, name))) copyFileSync(join(root, name), join(scratch, name))
    }
    const raw = execFileSync(
      "go",
      ["list", "-mod=readonly", `-modfile=${join(scratch, "go.mod")}`, "-m", "-json", "all"],
      {
        cwd: root,
        env: { ...process.env, GOWORK: "off", GO111MODULE: "on", GOFLAGS: "-mod=readonly" },
        encoding: "utf8",
      },
    )
    // go list emits a sequence of top-level JSON objects, each beginning at column zero.
    const graph = raw
      .trim()
      .split(/\n(?=\{)/)
      .map((s) => JSON.parse(s) as { Path: string; Dir?: string })
    for (const m of selected) {
      const source = declaration.sources.find(
        (s) => m.web === s.webPrefix + m.id && m.import === `${s.module}/modules/${m.id}`,
      )
      if (!source || !m.web) throw new Error(`Invalid generated module source: ${m.id}`)
      const dir = graph.find((g) => g.Path === source.module)?.Dir
      if (!dir) throw new Error(`Download the app-selected source ${source.module} before building`)
      const directory = realpathSync(dir)
      const path = `modules/${m.id}/web/index.tsx`
      const entry = realpathSync(join(directory, path))
      const rel = relative(directory, entry)
      if (!rel || rel === ".." || rel.startsWith(`..${sep}`) || isAbsolute(rel)) {
        throw new Error(`Module ${m.id} web entry escapes its selected source`)
      }
      entries[m.web] = { directory, path }
    }
    return entries
  } finally {
    rmSync(scratch, { recursive: true, force: true })
  }
}

if (process.argv[1] && resolve(process.argv[1]) === fileURLToPath(import.meta.url)) {
  if (process.argv[2] !== "--typecheck") throw new Error("usage: node scripts/module-sources.ts --typecheck")
  const root = resolve(dirname(fileURLToPath(import.meta.url)), "..")
  const declaration = JSON.parse(
    readFileSync(join(root, "web/src/generated/studio.sources.json"), "utf8"),
  ) as Declaration
  const entries = moduleSources(root, declaration)
  const base = JSON.parse(readFileSync(join(root, "tsconfig.json"), "utf8"))
  const paths = { ...base.compilerOptions.paths }
  for (const [specifier, source] of Object.entries(entries)) paths[specifier] = [join(source.directory, source.path)]
  const config = join(root, ".manifold.tsconfig.json")
  try {
    writeFileSync(config, `${JSON.stringify({ extends: "./tsconfig.json", compilerOptions: { paths } }, null, 2)}\n`)
    execFileSync(join(root, "node_modules/.bin/tsc"), ["--noEmit", "-p", config], { cwd: root, stdio: "inherit" })
  } finally {
    rmSync(config, { force: true })
  }
}
