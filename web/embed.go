// Package web embeds the desktop icon and optional generated Nuxt client.
package web

import "embed"

//go:embed public/book.png
var Icon []byte

//go:embed all:embedded
var Assets embed.FS
