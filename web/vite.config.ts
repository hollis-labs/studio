import { existsSync, mkdirSync, writeFileSync } from "node:fs"
import { resolve } from "node:path"
import { surfacePage } from "@hollis-labs/surface-page/vite"
import tailwindcss from "@tailwindcss/vite"
import { defineConfig } from "vite"
import { moduleSources } from "../scripts/module-sources"
import sources from "./src/generated/studio.sources.json"

// Manifold builds from cmd/studio/manifold.yaml with SURFACE_APP (picks
// src/generated/<app>.ts, written by `manifold generate`) and SURFACE_OUT (the app's webui/dist,
// which the binary embeds).
const app = process.env.SURFACE_APP ?? "studio"
const root = import.meta.dirname
const generated = resolve(root, `src/generated/${app}.ts`)
if (!existsSync(generated)) {
  throw new Error(`no ${generated}: run \`make generate\` first`)
}
const outDir = process.env.SURFACE_OUT ?? resolve(root, `../cmd/${app}/webui/dist`)
const api = process.env.SURFACE_API ?? "http://127.0.0.1:8191"

export default defineConfig({
  root,
  base: "/",
  plugins: [
    tailwindcss(),
    surfacePage({ moduleSources: moduleSources(resolve(root, ".."), sources) }),
    {
      // emptyOutDir removes dist/.gitkeep, which the Go embed needs to compile when unbuilt.
      name: "keep-gitkeep",
      closeBundle() {
        mkdirSync(outDir, { recursive: true })
        writeFileSync(resolve(outDir, ".gitkeep"), "")
      },
    },
  ],
  resolve: {
    alias: { "@": resolve(root, "src"), "@surface/app": generated },
  },
  build: {
    outDir,
    emptyOutDir: true,
    chunkSizeWarningLimit: 6000,
    // Two pages: the app, and one gallery specimen alone (specimen.html), which the Component
    // Workbench (modules/bench) frames. Both go into dist and the binary embeds both.
    rollupOptions: { input: { main: resolve(root, "index.html"), specimen: resolve(root, "specimen.html") } },
  },
  server: {
    fs: { allow: [resolve(root, "..")] },
    proxy: { "/api": { target: api, ws: true }, "/mcp": api },
  },
})
