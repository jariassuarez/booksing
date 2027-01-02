// Package templates embeds the offline catalog pages and their shared assets.
package templates

import "embed"

//go:embed *.html catalog.css booksing.js
var FS embed.FS
