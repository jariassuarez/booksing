package main

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed all:web/embedded
var assets embed.FS

func frontend() http.Handler {
	const dir = "web/embedded/public"
	if _, err := fs.Stat(assets, dir+"/index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "UI unavailable. Run bun run generate in web and rebuild Booksing.", http.StatusServiceUnavailable)
		})
	}
	public, _ := fs.Sub(assets, dir)
	return http.FileServer(http.FS(public))
}
