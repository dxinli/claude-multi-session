// Package web embeds the browser page.
package web

import "embed"

// FS holds index.html, app.js, terminal.js, style.css and vendor assets.
//
//go:embed index.html app.js taskboard.js terminal.js style.css vendor
var FS embed.FS
