package catalog

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/testutil"
	"github.com/jariassuarez/booksing/v12/templates"
)

func TestOfflineCatalog(t *testing.T) {
	input, output := t.TempDir(), filepath.Join(t.TempDir(), "Library with spaces")
	inputs := map[string][]byte{
		"alice.epub": testutil.ReadFile(t, "../../testdata/import/gutenberg/pg11.epub"),
		"note.pdf":   testutil.ColorPDF("Field Notes", "0.9 0.2 0.05", "0 0 1"), "book.CBZ": testutil.MakeZIP(t, testutil.ComicEntries(t)), "book.cbr": testutil.MakeRAR(testutil.ComicEntries(t)),
		"broken.pdf": []byte("bad"),
	}
	for name, data := range inputs {
		testutil.Check(t, os.WriteFile(filepath.Join(input, name), data, 0444))
	}
	var log bytes.Buffer
	args := []string{"-input", input, "-output", output, "-lang", "en", "-readers"}
	command := func(extra ...string) error { log.Reset(); return RunCLI(append(args, extra...), &log) }
	testutil.Check(t, command())
	read := func(name string) []byte { return testutil.ReadFile(t, filepath.Join(output, name)) }
	var state catalogState
	testutil.Check(t, json.Unmarshal(read(catalogManifest), &state))
	if len(state.Books) != 4 || !bytes.Contains(read("report.html"), []byte("Rejected")) {
		t.Fatal(state)
	}
	for _, b := range state.Books {
		html := string(read(b.Detail.Path))
		if !bytes.Contains(read("index.html"), []byte(b.Detail.Path)) {
			t.Fatal(b.Path)
		}
		checkOriginalLink(t, html, output, filepath.Join(input, b.Path))
		switch b.Format {
		case "cbz", "cbr":
			if len(b.Images) != 3 || !bytes.Equal(read(b.Images[1].Path), testutil.PageImage(t, 2)) {
				t.Fatal(b.Images)
			}
		case "epub":
			if !strings.Contains(html, `id="read"`) || b.Note != "" {
				t.Fatal(b.Note)
			}
		case "pdf":
			if b.Pages != 2 || !b.HasCover || !strings.Contains(html, "Read PDF") ||
				!strings.Contains(html, "../"+b.CoverPath) || !bytes.Contains(read("index.html"), []byte(b.CoverPath)) {
				t.Fatal("missing PDF cover or link")
			}
			testutil.CheckPDFCover(t, read(b.CoverPath))
		}
	}
	testutil.Check(t, command("-audit"))
	testutil.Check(t, os.WriteFile(filepath.Join(input, "added.pdf"), testutil.MakePDF("More"), 0600))
	testutil.Check(t, command())
	if !strings.Contains(log.String(), "5 books") || !strings.Contains(log.String(), "5 reused") {
		t.Fatal(log.String())
	}
	testutil.Check(t, command("-retry", "broken.pdf"))
	if !strings.Contains(log.String(), "Rejected") {
		t.Fatal(log.String())
	}

	testutil.CheckCompactOutput(t, output, true)
	b := state.Books[state.Files["book.cbr"].Hash]
	testutil.Check(t, os.Remove(filepath.Join(output, b.CoverPath)))
	testutil.Check(t, os.Remove(filepath.Join(output, b.Detail.Path)))
	testutil.Check(t, os.WriteFile(filepath.Join(output, b.Images[1].Path), []byte("modified"), 0600))
	if command("-audit") == nil || !strings.Contains(log.String(), "3 issue(s)") {
		t.Fatal(log.String())
	}
	if string(read(b.Images[1].Path)) != "modified" {
		t.Fatal("audit changed output")
	}
	testutil.Check(t, command("-repair"))
	testutil.Check(t, command("-audit"))
	backups, err := filepath.Glob(filepath.Join(output, "preserved-*", "*"))
	testutil.Check(t, err)
	if len(backups) != 1 || string(testutil.ReadFile(t, backups[0])) != "modified" || !bytes.Equal(read(b.Images[1].Path), testutil.PageImage(t, 2)) {
		t.Fatal("repair did not preserve the damaged preview")
	}
	for name, data := range inputs {
		if !bytes.Equal(testutil.ReadFile(t, filepath.Join(input, name)), data) {
			t.Fatal(name)
		}
	}
}

func TestOfflineRefusesUnsafeOutput(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	testutil.Check(t, os.WriteFile(filepath.Join(out, "index.html"), []byte("original"), 0600))
	for _, dest := range []string{in, filepath.Join(in, "books"), out} {
		if RunCLI([]string{"-input", in, "-output", dest}, io.Discard) == nil {
			t.Fatal("accepted", dest)
		}
	}
	if string(testutil.ReadFile(t, filepath.Join(out, "index.html"))) != "original" {
		t.Fatal("overwritten")
	}
}

func TestExistingPDFCatalog(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	nested := filepath.Join(input, "Books", "Colección", "2026")
	testutil.Check(t, os.MkdirAll(nested, 0755))
	pdf := testutil.MakePDF("First Page")
	testutil.Check(t, os.WriteFile(filepath.Join(nested, "book.PDF"), pdf, 0444))
	testutil.Check(t, os.WriteFile(filepath.Join(input, "comic.cbz"), testutil.MakeZIP(t, testutil.ComicEntries(t)), 0444))
	opt := Options{Input: input, Output: output, readers: false}
	testutil.Check(t, Generate(opt, io.Discard))
	manifest := filepath.Join(output, catalogManifest)
	var state catalogState
	testutil.Check(t, json.Unmarshal(testutil.ReadFile(t, manifest), &state))
	key := filepath.Join("Books", "Colección", "2026", "book.PDF")
	rec := state.Files[key]
	item := state.Books[rec.Hash]
	if !item.HasCover {
		t.Fatal("no PDF cover with optional readers disabled")
	}
	// Reproduce a manifest from a version that did not generate PDF artwork.
	testutil.Check(t, os.Remove(filepath.Join(output, item.CoverPath)))
	rec.Cover = ""
	item.CoverPath, item.CoverDigest, item.HasCover = "", "", false
	state.Files[key], state.Books[rec.Hash] = rec, item
	raw, err := json.Marshal(state)
	testutil.Check(t, err)
	testutil.Check(t, os.WriteFile(manifest, raw, 0600))

	var log bytes.Buffer
	testutil.Check(t, Generate(opt, &log))
	if !strings.Contains(log.String(), "1 reused") {
		t.Fatal(log.String())
	}
	var next catalogState
	testutil.Check(t, json.Unmarshal(testutil.ReadFile(t, manifest), &next))
	got := next.Books[rec.Hash]
	testutil.CheckPDFCover(t, testutil.ReadFile(t, filepath.Join(output, got.CoverPath)))
	log.Reset()
	testutil.Check(t, Generate(opt, &log))
	if !strings.Contains(log.String(), "2 reused") {
		t.Fatal(log.String())
	}
	testutil.Check(t, os.Remove(filepath.Join(output, got.CoverPath)))
	opt.Audit = true
	if Generate(opt, io.Discard) == nil {
		t.Fatal("missing cover passed audit")
	}
	opt.Audit, opt.Repair = false, true
	testutil.Check(t, Generate(opt, io.Discard))
	testutil.CheckPDFCover(t, testutil.ReadFile(t, filepath.Join(output, got.CoverPath)))
	if !bytes.Equal(testutil.ReadFile(t, filepath.Join(nested, "book.PDF")), pdf) {
		t.Fatal("source changed")
	}
}

func TestSharedAssets(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	testutil.Check(t, os.WriteFile(filepath.Join(input, "stories.cbz"), testutil.MakeZIP(t, testutil.ComicEntries(t)), 0600))
	args := []string{"-input", input, "-output", output}
	testutil.Check(t, RunCLI(args, io.Discard))
	state := readCatalog(t, output)
	if len(state.Assets) != 2 {
		t.Fatal(state.Assets)
	}
	script := filepath.Join(output, "assets", "booksing.js")
	css := filepath.Join(output, "assets", "catalog.css")
	testutil.Check(t, os.WriteFile(script, []byte("modified"), 0600))
	testutil.Check(t, os.Remove(css))
	if RunCLI(append(args, "-audit"), io.Discard) == nil || RunCLI(args, io.Discard) == nil {
		t.Fatal("modified shared files should require repair")
	}
	if string(testutil.ReadFile(t, script)) != "modified" {
		t.Fatal("modified script was overwritten")
	}
	testutil.Check(t, RunCLI(append(args, "-repair"), io.Discard))
	testutil.Check(t, RunCLI(append(args, "-audit"), io.Discard))
	backup, err := filepath.Glob(filepath.Join(output, "preserved-*", "booksing.js"))
	testutil.Check(t, err)
	if len(backup) != 1 || string(testutil.ReadFile(t, backup[0])) != "modified" {
		t.Fatal("missing backup", backup)
	}
	for _, file := range []string{css, script} {
		want, err := templates.FS.ReadFile(filepath.Base(file))
		testutil.Check(t, err)
		if !bytes.Equal(testutil.ReadFile(t, file), want) {
			t.Fatal(file)
		}
	}
}
