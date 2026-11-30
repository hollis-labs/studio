import assert from "node:assert/strict"
import { test } from "node:test"
import { checkPins } from "./verify-surface.mjs"
const prefix = "@hollis-labs/surface-"
function fixture() {
  const version = "0.25.1"
  return [
    { dependencies: { [`${prefix}page`]: version }, devDependencies: { [`${prefix}ui`]: version } },
    { packages: { "": { dependencies: { [`${prefix}page`]: version }, devDependencies: { [`${prefix}ui`]: version } }, [`node_modules/${prefix}page`]: { version }, [`node_modules/${prefix}ui`]: { version } } },
    { registry: "https://raw.githubusercontent.com/hollis-labs/surface/{ref}/registry/r/{name}.json", ref: `v${version}`, uiDir: "web/src/components/ui", items: { theme: { files: { "web/src/components/surface.css": "hash" } }, button: { files: { "web/src/components/ui/button.tsx": "hash" } } } },
    `require (\n github.com/hollis-labs/surface v${version}\n)`,
    { version }, ["button"],
  ]
}
test("coherent exact release is accepted", () => assert.equal(checkPins(...fixture()), "0.25.1"))
for (const [name, mutate, expected] of [
  ["empty themeDir decoy rejected", (a) => { a[2].themeDir = ""; a[2].items.theme.files = { "surface.css": "hash" } }, /destination/],
  ["null themeDir rejected", (a) => { a[2].themeDir = null }, /destination/],
  ["alternate theme lock path rejected", (a) => { a[2].items.theme.files = { "surface.css": "hash" } }, /theme must lock/],
  ["Go local replacement rejected", (a) => { a[3] += "\nreplace github.com/hollis-labs/surface => ../surface\n" }, /must not replace/],
  ["Go version replacement rejected", (a) => { a[3] += "\nreplace (\n github.com/hollis-labs/surface v0.25.1 => github.com/hollis-labs/surface v0.20.0\n)\n" }, /must not replace/],
  ["npm root declaration mismatch rejected", (a) => { a[1].packages[""].dependencies[`${prefix}page`] = "0.0.1" }, /root declaration/],
  ["package update without copy refresh", (a) => { a[0].dependencies[`${prefix}page`] = "0.26.0" }, /upstream Surface registry/],
  ["stale Go dependency", (a) => { a[3] = a[3].replace("0.25.1", "0.20.0") }, /go.mod/],
  ["local registry cannot bless local hashes", (a) => { a[2].registry = "registry/r" }, /upstream Surface registry/],
  ["mutable registry ref rejected", (a) => { a[2].ref = "main" }, /upstream Surface registry/],
  ["removed theme lock entry rejected", (a) => { delete a[2].items.theme }, /theme must lock/],
  ["removed required component rejected", (a) => { delete a[2].items.button }, /missing required registry item button/],
  ["stale npm lock rejected", (a) => { a[1].packages[`node_modules/${prefix}page`].version = "0.20.0" }, /package-lock/],
  ["stale installed page rejected", (a) => { a[4].version = "0.20.0" }, /installed surface-page/],
  ["mixed nested framework rejected", (a) => { a[1].packages[`node_modules/other/node_modules/${prefix}chat`] = { version: "0.20.0" } }, /mixed Surface version/],
]) test(name, () => { const a = fixture(); mutate(a); assert.throws(() => checkPins(...a), expected) })
