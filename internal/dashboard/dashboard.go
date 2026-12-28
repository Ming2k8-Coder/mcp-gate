package dashboard

import _ "embed"

//go:generate go run gen_icons.go

//go:embed index.html
var HTML string

//go:embed style.css
var CSS string

//go:embed app.js
var appCoreJS string

//go:embed app_swarm.js
var appSwarmJS string

//go:embed app_overview.js
var appOverviewJS string

// JS combines all dashboard frontend modules into a single embedded bundle.
var JS = appCoreJS + "\n" + appSwarmJS + "\n" + appOverviewJS

//go:embed icon.svg
var IconSVG []byte

//go:embed icon.png
var IconPNG []byte

//go:embed favicon.ico
var FaviconICO []byte
