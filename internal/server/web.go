package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/jariassuarez/booksing/v12/comic"
	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/media"
	"github.com/jariassuarez/booksing/v12/internal/storage"
)

func (app *booksingApp) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/count", app.count)
	mux.HandleFunc("GET /api/cover", app.getCover)
	mux.HandleFunc("GET /api/download", app.downloadBook)
	mux.HandleFunc("GET /api/read", app.readBook)
	mux.HandleFunc("GET /api/search", app.searchAPI)
	mux.HandleFunc("POST /api/add", app.addBook)
	site := frontend()
	mux.Handle("GET /{$}", site)
	mux.Handle("GET /favicon.ico", site)
	mux.Handle("GET /book.png", site)
	mux.Handle("GET /_nuxt/", site)
	return mux
}

func respond(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("write JSON", "err", err)
	}
}

func searchError(w http.ResponseWriter, err error) {
	slog.Warn("search service unavailable", "err", err)
	http.Error(w, "Search unavailable", http.StatusBadGateway)
}

func (app *booksingApp) count(w http.ResponseWriter, r *http.Request) {
	count, err := app.searchDB.GetBookCount()
	if err != nil {
		searchError(w, err)
		return
	}
	respond(w, map[string]int64{"total": count})
}

func (app *booksingApp) searchAPI(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, offset := int64(9), int64(0)
	var err error
	if q.Has("l") {
		limit, err = strconv.ParseInt(q.Get("l"), 10, 64)
	}
	if err == nil && q.Has("o") {
		offset, err = strconv.ParseInt(q.Get("o"), 10, 64)
	}
	if err != nil || limit < 1 || limit > 100 || offset < 0 {
		http.Error(w, "Invalid page", http.StatusBadRequest)
		return
	}
	books, err := app.searchDB.GetBooks(q.Get("q"), limit, offset)
	if err != nil {
		searchError(w, err)
		return
	}
	if books.Items == nil {
		books.Items = []importer.Book{}
	}
	for i := range books.Items {
		b := &books.Items[i]
		b.Format = importer.FormatOf(b.Path)
		b.Path = downloadName(b)
		b.OriginalName = ""
		b.CoverPath = filepath.ToSlash(app.libraryPath(b.CoverPath))
		b.HasCover = b.CoverPath != ""
	}
	respond(w, books)
}

// Paths in existing indexes may be relative to the original working directory.
func (app *booksingApp) libraryPath(stored string) string {
	if stored == "" {
		return ""
	}
	abs, err := filepath.Abs(stored)
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(app.cfg.BookDir, abs)
	if err != nil || !filepath.IsLocal(rel) {
		return ""
	}
	return rel
}

func (app *booksingApp) getCover(w http.ResponseWriter, r *http.Request) {
	name := filepath.FromSlash(strings.TrimLeft(r.URL.Query().Get("file"), "/"))
	switch importer.FormatOf(name) {
	case "jpg", "jpeg", "png", "gif", "webp":
	default:
		http.NotFound(w, r)
		return
	}
	if !filepath.IsLocal(name) || !storage.Regular(app.library, name, -1) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeFileFS(w, r, app.library.FS(), filepath.ToSlash(name))
}

var documentID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,511}$`)

// Older documents only have a managed path. A suggested download name
// must be a single filename with the same format as the stored book.
func downloadName(b *importer.Book) string {
	name := b.OriginalName
	if name == "" || strings.ContainsAny(name, "/\\\x00\r\n") || importer.FormatOf(name) != importer.FormatOf(b.Path) {
		return filepath.Base(b.Path)
	}
	return name
}

func (app *booksingApp) openBook(w http.ResponseWriter, r *http.Request, disposition string) (*os.File, os.FileInfo) {
	hash := r.URL.Query().Get("hash")
	if !documentID.MatchString(hash) {
		http.Error(w, "Invalid book ID", http.StatusBadRequest)
		return nil, nil
	}
	book, err := app.searchDB.GetBook(hash)
	if errors.Is(err, ErrNotFound) {
		http.NotFound(w, r)
		return nil, nil
	}
	if err != nil {
		searchError(w, err)
		return nil, nil
	}
	name := app.libraryPath(book.Path)
	if importer.ContentType(importer.FormatOf(name)) == "" || !storage.Regular(app.library, name, -1) {
		http.NotFound(w, r)
		return nil, nil
	}
	f, err := app.library.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return nil, nil
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		f.Close()
		http.NotFound(w, r)
		return nil, nil
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if disposition == "attachment" || importer.FormatOf(name) == "pdf" {
		w.Header().Set("Content-Disposition", mime.FormatMediaType(disposition, map[string]string{"filename": downloadName(book)}))
	}
	return f, info
}

func (app *booksingApp) downloadBook(w http.ResponseWriter, r *http.Request) {
	f, info := app.openBook(w, r, "attachment")
	if f == nil {
		return
	}
	defer f.Close()
	if app.cfg.WebHookURL != "" && r.Method == http.MethodGet {
		go app.notifyDownload(r.Clone(context.Background()))
	}
	w.Header().Set("Content-Type", importer.ContentType(importer.FormatOf(info.Name())))
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (app *booksingApp) readBook(w http.ResponseWriter, r *http.Request) {
	f, info := app.openBook(w, r, "inline")
	if f == nil {
		return
	}
	defer f.Close()
	format := importer.FormatOf(info.Name())
	switch format {
	case "pdf":
		w.Header().Set("Content-Type", importer.ContentType(format))
		http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	case "cbz", "cbr":
		page, err := strconv.Atoi(r.URL.Query().Get("page"))
		if err != nil || page < 1 {
			http.Error(w, "Invalid page", http.StatusBadRequest)
			return
		}
		archive, err := comic.Open(f, info.Size(), format)
		if err != nil || page > archive.Pages() {
			http.NotFound(w, r)
			return
		}
		data, err := archive.Page(page)
		if err != nil {
			http.Error(w, "Could not read page", http.StatusUnprocessableEntity)
			return
		}
		w.Header().Set("Content-Type", mime.TypeByExtension(media.ImageExt(data)))
		w.Header().Set("Cache-Control", "private, max-age=86400")
		http.ServeContent(w, r, "page", info.ModTime(), bytes.NewReader(data))
	default:
		http.Error(w, "Download this format to read it", http.StatusUnsupportedMediaType)
	}
}

const maxUploadSize int64 = 256 << 20

func (app *booksingApp) addBook(w http.ResponseWriter, r *http.Request) {
	if app.importer == nil {
		http.Error(w, "Imports disabled", http.StatusServiceUnavailable)
		return
	}
	limit := maxUploadSize
	if app.cfg.MaxSize > 0 {
		limit = min(limit, app.cfg.MaxSize)
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit+(1<<20))
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "File too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "Invalid form", http.StatusBadRequest)
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, header, err := r.FormFile("uploadFile")
	if err != nil {
		http.Error(w, "Missing uploadFile", http.StatusBadRequest)
		return
	}
	defer file.Close()
	if header.Size > limit {
		http.Error(w, "File too large", http.StatusRequestEntityTooLarge)
		return
	}
	name := filepath.Base(header.Filename)
	format := importer.FormatOf(name)
	var prefix [8]byte
	n, _ := file.ReadAt(prefix[:], 0)
	if format == "" && bytes.HasPrefix(prefix[:n], []byte("PK\x03\x04")) {
		name, format = name+".epub", "epub"
	}
	signature := map[string]string{
		"docx": "PK\x03\x04", "xlsx": "PK\x03\x04", "xlsm": "PK\x03\x04", "xls": "\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1",
		"epub": "PK\x03\x04", "cbz": "PK\x03\x04", "cbr": "Rar!\x1a\x07", "pdf": "%PDF-"}
	if signature[format] == "" || !bytes.HasPrefix(prefix[:n], []byte(signature[format])) || !filepath.IsLocal(name) {
		http.Error(w, "Unsupported file", http.StatusUnsupportedMediaType)
		return
	}
	root := app.importer.Inbox
	tmp, digest, err := storage.Stage(root, file, header.Size)
	if err == nil {
		defer root.Remove(tmp)
		err = storage.Publish(root, tmp, filepath.Join("uploads", digest, name), digest)
	}
	if err != nil {
		slog.Warn("save upload", "err", err)
		http.Error(w, "Cannot save file", http.StatusInternalServerError)
		return
	}
	app.importer.Schedule()
	w.WriteHeader(http.StatusAccepted)
	io.WriteString(w, "SUCCESS")
}
