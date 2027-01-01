package dashboard

import "embed"

//go:generate go run gen_icons.go

//go:embed index.html
var HTML string

//go:embed style.css
var CSS string

//go:embed app.mjs
var AppMJS string

//go:embed remote-auth.mjs
var RemoteAuthMJS string

//go:embed agent_stage.mjs
var AgentStageMJS string

//go:embed app_swarm.js
var AppSwarmJS string

//go:embed app_overview.js
var AppOverviewJS string

// JS combines embedded dashboard frontend modules for backward compatibility.
var JS = AppMJS + "\n" + AppSwarmJS + "\n" + AppOverviewJS

//go:embed kit/* vendor/*
var Assets embed.FS

//go:embed icon.svg
var IconSVG []byte

//go:embed favicon-32x32.png
var Favicon32PNG []byte

//go:embed icon.png
var IconPNG []byte

//go:embed icon-512.png
var Icon512PNG []byte

//go:embed favicon.ico
var FaviconICO []byte
