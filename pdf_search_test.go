package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
)

func readPDFIndex(t testing.TB, output string, item catalogItem) []string {
	t.Helper()
	if item.PDFText == nil {
		t.Fatal("missing PDF index", item.Note)
	}
	script := string(readFile(t, filepath.Join(output, item.PDFText.Path)))
	encoded, ok := strings.CutPrefix(script, `document.currentScript.pdfData="`)
	if !ok || !strings.HasSuffix(encoded, `"`) {
		t.Fatal("invalid index")
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(encoded, `"`))
	check(t, err)
	z, err := gzip.NewReader(bytes.NewReader(data))
	check(t, err)
	plain, err := io.ReadAll(z)
	check(t, err)
	check(t, z.Close())
	return strings.Split(string(plain), "\n")
}

func TestPDFSearch(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := options{input: input, output: output, libraryName: "Archivo"}
	name := "Contrato 100% #1.pdf"
	original := pdfStreams("Contrato", "BT /F1 10 Tf 8 180 Td (Inicio </script>) Tj ET\n", " ",
		`BT /F1 10 Tf 8 180 Td (Renovaci\363n) Tj 0 -18 Td (autom\341tica) Tj ET`)
	check(t, os.WriteFile(filepath.Join(input, name), original, 0600))
	check(t, os.WriteFile(filepath.Join(input, "duplicado.pdf"), original, 0600))
	run := func() catalogItem {
		t.Helper()
		check(t, generate(opt, io.Discard))
		state := readCatalog(t, output)
		return state.Books[state.Files[name].Hash]
	}
	item := run()
	pages := readPDFIndex(t, output, item)
	if item.IndexedPages != 2 || len(pages) != 3 || pages[0] != "Inicio </script>" || pages[1] != "" || pages[2] != "Renovación automática" {
		t.Fatalf("wrong page text %#v", pages)
	}
	read := func(path string) string { return string(readFile(t, filepath.Join(output, path))) }
	search := read("pdf-search.html")
	if strings.Count(search, "data-index=") != 1 || !strings.Contains(search, "<title>Buscar en PDF · Archivo</title>") ||
		!strings.Contains(search, "#page=") || !strings.Contains(read("index.html"), `href="pdf-search.html"`) {
		t.Fatal("missing PDF search link, unique results, page links or custom title")
	}
	checkOriginalLink(t, search, filepath.Join(input, name))
	checkCompactOutput(t, output, false)
	path := filepath.Join(output, item.PDFText.Path)
	before, err := os.Stat(path)
	check(t, err)
	opt.libraryName = "Biblioteca familiar"
	run()
	after, err := os.Stat(path)
	check(t, err)
	if !os.SameFile(before, after) || !strings.Contains(read("pdf-search.html"), "Biblioteca familiar") {
		t.Fatal("renaming should reuse the text index and refresh the title")
	}
	check(t, os.WriteFile(path, []byte("edited"), 0600))
	opt.audit = true
	if generate(opt, io.Discard) == nil || string(readFile(t, path)) != "edited" {
		t.Fatal("audit did not flag and preserve the edited PDF index")
	}
	opt.audit, opt.repair = false, true
	item = run()
	if readPDFIndex(t, output, item)[2] != pages[2] {
		t.Fatal("failed to restore index")
	}
	opt.audit, opt.repair = true, false
	run()
	opt.audit, opt.noPDFText = false, true
	if run().PDFText != nil || strings.Contains(read("index.html"), "pdf-search.html") {
		t.Fatal("disabled search is still linked")
	}
	opt.noPDFText = false
	item = run()
	if readPDFIndex(t, output, item)[2] != pages[2] || !bytes.Equal(readFile(t, filepath.Join(input, name)), original) {
		t.Fatal("failed to re-enable search or source modified")
	}
}

func TestOptionalPDFOCR(t *testing.T) {
	pdf := pdfStreams("Scan", " ", "BT /F1 10 Tf 8 180 Td (Already searchable) Tj ET", " ")
	calls := 0
	ocr := func(img image.Image) (string, error) {
		if img == nil || img.Bounds().Empty() {
			t.Fatal("missing page image")
		}
		calls++
		if calls == 1 {
			return "", io.ErrUnexpectedEOF
		}
		return "renovación\n  automática", nil
	}
	text, err := pdfcover.Text(bytes.NewReader(pdf), int64(len(pdf)), 3, ocr)
	if err == nil || calls != 2 || len(text) != 3 || text[0] != "" || text[1] != "Already searchable" || text[2] != "renovación automática" {
		t.Fatal(calls, text, err)
	}
}

func TestOCRRequiresLocalTool(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ProgramFiles", t.TempDir())
	dir := t.TempDir()
	err := generate(options{input: t.TempDir(), output: dir, ocr: true}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "Tesseract") {
		t.Fatal("missing OCR setup error", err)
	}
	entries, err := os.ReadDir(dir)
	check(t, err)
	if len(entries) != 0 {
		t.Fatal("created output with missing OCR tool")
	}
}
