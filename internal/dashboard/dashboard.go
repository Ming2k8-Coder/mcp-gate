package dashboard

import _ "embed"

//go:generate go run gen_icons.go

//go:embed index.html
var HTML string

//go:embed style.css
var CSS string

//go:embed app.js
var JS string

//go:embed icon.svg
var IconSVG []byte

//go:embed icon.png
var IconPNG []byte

//go:embed favicon.ico
var FaviconICO []byte
