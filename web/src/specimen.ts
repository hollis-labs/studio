// The page of one gallery specimen (specimen.html?specimen=<id>&palette=&theme=&type=), which the
// Component Workbench (modules/bench) frames. Surface's registry/README.md, "One specimen on its own page".
import "./specimen.css"
import { mountSpecimen } from "@hollis-labs/surface-page/gallery"

mountSpecimen(document.getElementById("root") as HTMLElement)
