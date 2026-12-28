package dashboard

import _ "embed"

//go:embed index.html
var HTML string

//go:embed style.css
var CSS string

//go:embed app.js
var JS string
