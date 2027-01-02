package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

func request(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	return w
}

func postBook(t *testing.T, h http.Handler, name string, data []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	f, err := form.CreateFormFile("uploadFile", name)
	testutil.Check(t, err)
	_, err = f.Write(data)
	testutil.Check(t, err)
	testutil.Check(t, form.Close())
	r := httptest.NewRequest("POST", "/api/add", &buf)
	r.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestUploadAndRead(t *testing.T) {
	db := new(searchIndex)
	im := serverImporter(t, t.TempDir(), db)
	app := booksingApp{searchDB: db, importer: im, cfg: configuration{Config: im.Config}, library: im.Library}
	h := app.routes()
	files := map[string][]byte{
		"pdf": testutil.MakePDF(""), "epub": testutil.ReadFile(t, "../../testdata/import/gutenberg/pg11.epub"),
		"cbz": testutil.MakeZIP(t, testutil.ComicEntries(t)), "cbr": testutil.MakeRAR(testutil.ComicEntries(t)),
	}
	for format, data := range testutil.OfficeFiles(t) {
		files[format] = data
	}
	const stem = "Canción del niño y pingüino"
	for format, data := range files {
		w := postBook(t, h, stem+"."+format, data)
		if w.Code != 202 {
			t.Fatalf("%s: %d %s", format, w.Code, w.Body)
		}
	}
	if len(im.Wake) != 1 {
		t.Fatal("uploads should schedule one scan")
	}
	if s := im.Refresh(); s != (importer.Stats{Indexed: len(files)}) {
		t.Fatal(s)
	}
	if w := request(h, "/api/count"); w.Code != 200 || strings.TrimSpace(w.Body.String()) != fmt.Sprintf(`{"total":%d}`, len(files)) {
		t.Fatal(w)
	}
	w := request(h, "/api/search?q="+url.QueryEscape(stem))
	var result SearchResult
	testutil.Check(t, json.Unmarshal(w.Body.Bytes(), &result))
	if int(result.Total) != len(files) || len(result.Items) != len(files) || strings.Contains(w.Body.String(), im.Config.BookDir) {
		t.Fatal(w.Body)
	}
	for _, book := range result.Items {
		t.Run(book.Format, func(t *testing.T) {
			name := stem + "." + book.Format
			if book.Path != name {
				t.Fatalf("search filename %q, want %q", book.Path, name)
			}
			w := request(h, "/api/download?hash="+book.Hash)
			if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), files[book.Format]) || w.Header().Get("Content-Type") != importer.ContentType(book.Format) {
				t.Fatalf("download: %d %s", w.Code, w.Header())
			}
			checkDisposition(t, w, "attachment", name)
			read := "/api/read?hash=" + book.Hash
			switch book.Format {
			case "epub", "docx", "xlsx", "xlsm", "xls":
				if got := request(h, read).Code; got != 415 {
					t.Fatal(got)
				}
			case "pdf":
				if book.Title != "Canción Del Niño Y Pingüino" || !book.HasCover {
					t.Fatal(book)
				}
				cover := request(h, "/api/cover?file="+url.QueryEscape(book.CoverPath))
				if cover.Code != http.StatusOK || cover.Header().Get("Content-Type") != "image/jpeg" {
					t.Fatal(cover.Code, cover.Header())
				}
				testutil.CheckPDFCover(t, cover.Body.Bytes())
				req := httptest.NewRequest("GET", read, nil)
				req.Header.Set("Range", "bytes=0-4")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != 206 || w.Body.String() != "%PDF-" {
					t.Fatal(w)
				}
				checkDisposition(t, w, "inline", name)
			case "cbz", "cbr":
				if book.Title != "Deep Space" || book.Pages != 3 || book.SeriesIndex != 2 || !book.HasCover {
					t.Fatal(book)
				}
				w := request(h, "/api/cover?file="+url.QueryEscape(book.CoverPath))
				if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), testutil.PageImage(t, 1)) {
					t.Fatal(w.Code)
				}
				for i, value := range []uint8{1, 2, 10} {
					w := request(h, fmt.Sprintf("%s&page=%d", read, i+1))
					if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), testutil.PageImage(t, value)) {
						t.Fatalf("page %d: %d", i+1, w.Code)
					}
				}
				if got := request(h, read+"&page=4").Code; got != 404 {
					t.Fatal(got)
				}
			}
		})
	}
}

func checkDisposition(t *testing.T, w *httptest.ResponseRecorder, mode, name string) {
	t.Helper()
	got, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
	testutil.Check(t, err)
	if got != mode || params["filename"] != name {
		t.Fatalf("got %q, want %s with filename %q", w.Header().Get("Content-Disposition"), mode, name)
	}
}

func TestDownloadLegacyBook(t *testing.T) {
	db := new(searchIndex)
	im := serverImporter(t, t.TempDir(), db)
	const name = "Edición anterior.pdf"
	testutil.Check(t, im.Library.WriteFile(name, testutil.MakePDF("Title"), 0600))
	db.added = []importer.Book{{Hash: "legacy", Path: filepath.Join(im.Config.BookDir, name)}}
	app := booksingApp{searchDB: db, cfg: configuration{Config: im.Config}, library: im.Library}
	h := app.routes()
	for _, invalid := range []string{"", "../otra.pdf", `carpeta\otra.pdf`, "otra.exe", "line\nbreak.pdf"} {
		db.added[0].OriginalName = invalid
		checkDisposition(t, request(h, "/api/download?hash=legacy"), "attachment", name)
	}
}

func TestAPIErrors(t *testing.T) {
	db := &searchIndex{fail: true}
	im := serverImporter(t, t.TempDir(), db)
	app := booksingApp{searchDB: db, cfg: configuration{Config: im.Config}, library: im.Library}
	h := app.routes()
	for path, status := range map[string]int{
		"/api/search": 502, "/api/count": 502, "/api/search?l=-1": 400, "/api/search?o=bad": 400,
		"/api/download?hash=missing": 404, "/api/cover?file=media.pdf": 404,
		"/api/cover?file=../book.png": 404, "/api/download": 400,
	} {
		if got := request(h, path).Code; got != status {
			t.Errorf("%s: %d", path, got)
		}
	}
	if w := postBook(t, h, "doc.pdf", testutil.MakePDF("test")); w.Code != 503 {
		t.Fatal(w.Code)
	}
	app.importer = im
	if w := postBook(t, h, "invalid.cbz", []byte("plain text")); w.Code != 415 {
		t.Fatal(w.Code)
	}
	app.cfg.MaxSize = 10
	if w := postBook(t, h, "doc.pdf", testutil.MakePDF("test")); w.Code != 413 {
		t.Fatal(w.Code)
	}
}
