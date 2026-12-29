package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func readPDFIndex(t testing.TB, output string, item catalogItem) []string {
	t.Helper()
	if item.PDFText == nil {
		t.Fatal("missing PDF index", item.Note)
	}
	return readTextLines(t, output, *item.PDFText)
}

func readTextLines(t testing.TB, output string, index artifact) []string {
	t.Helper()
	script := string(readFile(t, filepath.Join(output, index.Path)))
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
	if strings.Count(search, "data-index=") != 1 || !strings.Contains(search, "<title>Buscar en archivos · Archivo</title>") ||
		!strings.Contains(search, "#page=") || !strings.Contains(read("index.html"), `href="pdf-search.html"`) {
		t.Fatal("missing PDF search link, unique results, page links or custom title")
	}
	checkOriginalLink(t, search, output, filepath.Join(input, name))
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
	// An existing catalog may have been generated without PDF indexing.
	opt.audit = false
	state := readCatalog(t, output)
	state.PDFMode = ""
	item.PDFText, item.IndexedPages = nil, 0
	state.Books[item.Hash] = item
	raw, err := json.Marshal(state)
	check(t, err)
	check(t, os.WriteFile(filepath.Join(output, catalogManifest), raw, 0600))
	item = run()
	if readPDFIndex(t, output, item)[2] != pages[2] || !bytes.Equal(readFile(t, filepath.Join(input, name)), original) {
		t.Fatal("automatic PDF text upgrade failed or source modified")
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
	cover, text, err := pdfcover.Extract(bytes.NewReader(pdf), int64(len(pdf)), true, 3, ocr)
	if len(cover) == 0 || err == nil || calls != 2 || len(text) != 3 || text[0] != "" || text[1] != "Already searchable" || text[2] != "renovación automática" {
		t.Fatal(calls, text, err)
	}
}

func TestOCROptIn(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ProgramFiles", t.TempDir())
	input, output := t.TempDir(), t.TempDir()
	args := []string{"-input", input, "-output", output}
	if err := run(append(args, "-pdf-text=false"), io.Discard); err == nil {
		t.Fatal("unexpected PDF indexing switch")
	}
	if err := run(append(args, "-ocr"), io.Discard); err == nil || !strings.Contains(err.Error(), "Tesseract") {
		t.Fatal("expected an actionable OCR setup error", err)
	}
	entries, err := os.ReadDir(output)
	check(t, err)
	if len(entries) > 0 {
		t.Fatal("created output with invalid OCR settings")
	}
	check(t, run(args, io.Discard))
	if readCatalog(t, output).PDFMode != "text" {
		t.Fatal("default generation enabled OCR")
	}
}

// Draw a real scan as an inline JPEG. The PDF has no text objects on this page.
func scanStream(t testing.TB) string {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 900, 1200))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	f, err := opentype.Parse(goregular.TTF)
	check(t, err)
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 50, DPI: 72})
	check(t, err)
	defer face.Close()
	d := font.Drawer{Dst: img, Src: image.Black, Face: face}
	for i, line := range []string{"Searchable books", "Café y renovación automática"} {
		d.Dot = fixed.P(65, 160+i*120)
		d.DrawString(line)
	}
	var data bytes.Buffer
	check(t, jpeg.Encode(&data, img, &jpeg.Options{Quality: 96}))
	return fmt.Sprintf("q 180 0 0 240 0 0 cm BI /W 900 /H 1200 /CS /G /BPC 8 /F /DCTDecode ID\n%s\nEI Q\n", data.Bytes())
}

func TestTesseractOCR(t *testing.T) {
	if os.Getenv("BOOKSING_TEST_OCR") != "1" {
		t.Skip("set BOOKSING_TEST_OCR=1 with Spanish and English Tesseract data installed")
	}
	input, output := t.TempDir(), t.TempDir()
	original := pdfStreams("Scan", "BT /F1 10 Tf 8 180 Td (Original text) Tj ET", scanStream(t))
	check(t, os.WriteFile(filepath.Join(input, "scan.pdf"), original, 0600))
	args := []string{"-input", input, "-output", output}
	index := func(extra ...string) catalogItem {
		t.Helper()
		check(t, run(append(args, extra...), io.Discard))
		state := readCatalog(t, output)
		return state.Books[state.Files["scan.pdf"].Hash]
	}
	if got := readPDFIndex(t, output, index()); len(got) != 2 || got[0] != "Original text" || got[1] != "" {
		t.Fatalf("unexpected embedded text %q", got)
	}
	item := index("-ocr")
	if mode := readCatalog(t, output).PDFMode; mode != "ocr-spa+eng" {
		t.Fatalf("unexpected Tesseract language order %q", mode)
	}
	got := readPDFIndex(t, output, item)
	if len(got) != 2 || got[0] != "Original text" || !strings.Contains(got[1], "Searchable books") ||
		!strings.Contains(got[1], "renovación automática") || item.IndexedPages != 2 {
		t.Fatalf("unexpected OCR text %q, note %q", got, item.Note)
	}
	before, err := os.Stat(filepath.Join(output, item.PDFText.Path))
	check(t, err)
	again := index("-ocr")
	after, err := os.Stat(filepath.Join(output, again.PDFText.Path))
	check(t, err)
	if !os.SameFile(before, after) || readPDFIndex(t, output, index())[1] != "" {
		t.Fatal("expected reuse and independent embedded-text mode")
	}
	check(t, run(append(args, "-audit"), io.Discard))
	checkCompactOutput(t, output, false)
}
