package server

import (
	"io/fs"
	"net/http"

	"github.com/jariassuarez/booksing/v12/web"
)

func frontend() http.Handler {
	const dir = "embedded/public"
	if _, err := fs.Stat(web.Assets, dir+"/index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "UI unavailable. Run bun run generate in web and rebuild Booksing.", http.StatusServiceUnavailable)
		})
	}
	public, _ := fs.Sub(web.Assets, dir)
	return http.FileServer(http.FS(public))
}
