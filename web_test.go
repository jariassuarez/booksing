package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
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
	check(t, err)
	_, err = f.Write(data)
	check(t, err)
	check(t, form.Close())
	r := httptest.NewRequest("POST", "/api/add", &buf)
	r.Header.Set("Content-Type", form.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestUploadAndRead(t *testing.T) {
	db := new(memoryIndex)
	im := testImporter(t, t.TempDir(), db)
	app := booksingApp{searchDB: db, importer: im, cfg: im.cfg, library: im.library}
	h := app.routes()
	files := map[string][]byte{
		"pdf": makePDF(""), "epub": readFile(t, "testdata/import/gutenberg/pg11.epub"),
		"cbz": makeZIP(t, comicEntries(t)), "cbr": makeRAR(comicEntries(t)),
	}
	for format, data := range officeFiles(t) {
		files[format] = data
	}
	for format, data := range files {
		w := postBook(t, h, "My Book."+format, data)
		if w.Code != 202 {
			t.Fatalf("%s: %d %s", format, w.Code, w.Body)
		}
	}
	if len(im.wake) != 1 {
		t.Fatal("uploads should schedule one scan")
	}
	if s := im.refresh(); s != (scanStats{Indexed: len(files)}) {
		t.Fatal(s)
	}
	if w := request(h, "/api/count"); w.Code != 200 || strings.TrimSpace(w.Body.String()) != fmt.Sprintf(`{"total":%d}`, len(files)) {
		t.Fatal(w)
	}
	w := request(h, "/api/search?q=My%20Book")
	var result SearchResult
	check(t, json.Unmarshal(w.Body.Bytes(), &result))
	if int(result.Total) != len(files) || len(result.Items) != len(files) || strings.Contains(w.Body.String(), im.cfg.BookDir) {
		t.Fatal(w.Body)
	}
	for _, book := range result.Items {
		t.Run(book.Format, func(t *testing.T) {
			w := request(h, "/api/download?hash="+book.Hash)
			if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), files[book.Format]) || w.Header().Get("Content-Type") != contentTypes[book.Format] {
				t.Fatalf("download: %d %s", w.Code, w.Header())
			}
			read := "/api/read?hash=" + book.Hash
			switch book.Format {
			case "epub", "docx", "xlsx", "xlsm", "xls":
				if got := request(h, read).Code; got != 415 {
					t.Fatal(got)
				}
			case "pdf":
				if book.Title != "My Book" || !book.HasCover {
					t.Fatal(book)
				}
				cover := request(h, "/api/cover?file="+url.QueryEscape(book.CoverPath))
				if cover.Code != http.StatusOK || cover.Header().Get("Content-Type") != "image/jpeg" {
					t.Fatal(cover.Code, cover.Header())
				}
				checkPDFCover(t, cover.Body.Bytes())
				req := httptest.NewRequest("GET", read, nil)
				req.Header.Set("Range", "bytes=0-4")
				w := httptest.NewRecorder()
				h.ServeHTTP(w, req)
				if w.Code != 206 || w.Body.String() != "%PDF-" || w.Header().Get("Content-Disposition") != "inline" {
					t.Fatal(w)
				}
			case "cbz", "cbr":
				if book.Title != "Deep Space" || book.Pages != 3 || book.SeriesIndex != 2 || !book.HasCover {
					t.Fatal(book)
				}
				w := request(h, "/api/cover?file="+url.QueryEscape(book.CoverPath))
				if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), pageImage(t, 1)) {
					t.Fatal(w.Code)
				}
				for i, value := range []uint8{1, 2, 10} {
					w := request(h, fmt.Sprintf("%s&page=%d", read, i+1))
					if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), pageImage(t, value)) {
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

func TestAPIErrors(t *testing.T) {
	db := &memoryIndex{fail: true}
	im := testImporter(t, t.TempDir(), db)
	app := booksingApp{searchDB: db, cfg: im.cfg, library: im.library}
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
	if w := postBook(t, h, "doc.pdf", makePDF("test")); w.Code != 503 {
		t.Fatal(w.Code)
	}
	app.importer = im
	if w := postBook(t, h, "invalid.cbz", []byte("plain text")); w.Code != 415 {
		t.Fatal(w.Code)
	}
	app.cfg.MaxSize = 10
	if w := postBook(t, h, "doc.pdf", makePDF("test")); w.Code != 413 {
		t.Fatal(w.Code)
	}
}
