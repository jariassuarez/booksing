package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineCatalog(t *testing.T) {
	input, output := t.TempDir(), filepath.Join(t.TempDir(), "Library with spaces")
	inputs := map[string][]byte{
		"alice.epub": readFile(t, "testdata/import/gutenberg/pg11.epub"),
		"note.pdf":   colorPDF("Field Notes", "0.9 0.2 0.05", "0 0 1"), "book.CBZ": makeZIP(t, comicEntries(t)), "book.cbr": makeRAR(comicEntries(t)),
		"broken.pdf": []byte("bad"),
	}
	for name, data := range inputs {
		check(t, os.WriteFile(filepath.Join(input, name), data, 0444))
	}
	var log bytes.Buffer
	args := []string{"-input", input, "-output", output, "-lang", "en", "-readers"}
	command := func(extra ...string) error { log.Reset(); return run(append(args, extra...), &log) }
	check(t, command())
	read := func(name string) []byte { return readFile(t, filepath.Join(output, name)) }
	var state catalogState
	check(t, json.Unmarshal(read(catalogManifest), &state))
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
			if len(b.Images) != 3 || !bytes.Equal(read(b.Images[1].Path), pageImage(t, 2)) {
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
			checkPDFCover(t, read(b.CoverPath))
		}
	}
	check(t, command("-audit"))
	check(t, os.WriteFile(filepath.Join(input, "added.pdf"), makePDF("More"), 0600))
	check(t, command())
	if !strings.Contains(log.String(), "5 books") || !strings.Contains(log.String(), "5 reused") {
		t.Fatal(log.String())
	}
	check(t, command("-retry", "broken.pdf"))
	if !strings.Contains(log.String(), "Rejected") {
		t.Fatal(log.String())
	}

	checkCompactOutput(t, output, true)
	b := state.Books[state.Files["book.cbr"].Hash]
	check(t, os.Remove(filepath.Join(output, b.CoverPath)))
	check(t, os.Remove(filepath.Join(output, b.Detail.Path)))
	check(t, os.WriteFile(filepath.Join(output, b.Images[1].Path), []byte("modified"), 0600))
	if command("-audit") == nil || !strings.Contains(log.String(), "3 issue(s)") {
		t.Fatal(log.String())
	}
	if string(read(b.Images[1].Path)) != "modified" {
		t.Fatal("audit changed output")
	}
	check(t, command("-repair"))
	check(t, command("-audit"))
	backups, err := filepath.Glob(filepath.Join(output, "preserved-*", "*"))
	check(t, err)
	if len(backups) != 1 || string(readFile(t, backups[0])) != "modified" || !bytes.Equal(read(b.Images[1].Path), pageImage(t, 2)) {
		t.Fatal("repair did not preserve the damaged preview")
	}
	for name, data := range inputs {
		if !bytes.Equal(readFile(t, filepath.Join(input, name)), data) {
			t.Fatal(name)
		}
	}
}

func TestOfflineRefusesUnsafeOutput(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(out, "index.html"), []byte("original"), 0600))
	for _, dest := range []string{in, filepath.Join(in, "books"), out} {
		if run([]string{"-input", in, "-output", dest}, io.Discard) == nil {
			t.Fatal("accepted", dest)
		}
	}
	if string(readFile(t, filepath.Join(out, "index.html"))) != "original" {
		t.Fatal("overwritten")
	}
}

func TestExistingPDFCatalog(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	nested := filepath.Join(input, "Books", "Colección", "2026")
	check(t, os.MkdirAll(nested, 0755))
	pdf := makePDF("First Page")
	check(t, os.WriteFile(filepath.Join(nested, "book.PDF"), pdf, 0444))
	check(t, os.WriteFile(filepath.Join(input, "comic.cbz"), makeZIP(t, comicEntries(t)), 0444))
	opt := options{input: input, output: output, readers: false}
	check(t, generate(opt, io.Discard))
	manifest := filepath.Join(output, catalogManifest)
	var state catalogState
	check(t, json.Unmarshal(readFile(t, manifest), &state))
	key := filepath.Join("Books", "Colección", "2026", "book.PDF")
	rec := state.Files[key]
	item := state.Books[rec.Hash]
	if !item.HasCover {
		t.Fatal("no PDF cover with optional readers disabled")
	}
	// Reproduce a manifest from a version that did not generate PDF artwork.
	check(t, os.Remove(filepath.Join(output, item.CoverPath)))
	rec.Cover = ""
	item.CoverPath, item.CoverDigest, item.HasCover = "", "", false
	state.Files[key], state.Books[rec.Hash] = rec, item
	raw, err := json.Marshal(state)
	check(t, err)
	check(t, os.WriteFile(manifest, raw, 0600))

	var log bytes.Buffer
	check(t, generate(opt, &log))
	if !strings.Contains(log.String(), "1 reused") {
		t.Fatal(log.String())
	}
	var next catalogState
	check(t, json.Unmarshal(readFile(t, manifest), &next))
	got := next.Books[rec.Hash]
	checkPDFCover(t, readFile(t, filepath.Join(output, got.CoverPath)))
	log.Reset()
	check(t, generate(opt, &log))
	if !strings.Contains(log.String(), "2 reused") {
		t.Fatal(log.String())
	}
	check(t, os.Remove(filepath.Join(output, got.CoverPath)))
	opt.audit = true
	if generate(opt, io.Discard) == nil {
		t.Fatal("missing cover passed audit")
	}
	opt.audit, opt.repair = false, true
	check(t, generate(opt, io.Discard))
	checkPDFCover(t, readFile(t, filepath.Join(output, got.CoverPath)))
	if !bytes.Equal(readFile(t, filepath.Join(nested, "book.PDF")), pdf) {
		t.Fatal("source changed")
	}
}

func TestSharedAssets(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(input, "stories.cbz"), makeZIP(t, comicEntries(t)), 0600))
	args := []string{"-input", input, "-output", output}
	check(t, run(args, io.Discard))
	state := readCatalog(t, output)
	if len(state.Assets) != 2 {
		t.Fatal(state.Assets)
	}
	script := filepath.Join(output, "assets", "booksing.js")
	css := filepath.Join(output, "assets", "catalog.css")
	check(t, os.WriteFile(script, []byte("modified"), 0600))
	check(t, os.Remove(css))
	if run(append(args, "-audit"), io.Discard) == nil || run(args, io.Discard) == nil {
		t.Fatal("modified shared files should require repair")
	}
	if string(readFile(t, script)) != "modified" {
		t.Fatal("modified script was overwritten")
	}
	check(t, run(append(args, "-repair"), io.Discard))
	check(t, run(append(args, "-audit"), io.Discard))
	backup, err := filepath.Glob(filepath.Join(output, "preserved-*", "booksing.js"))
	check(t, err)
	if len(backup) != 1 || string(readFile(t, backup[0])) != "modified" {
		t.Fatal("missing backup", backup)
	}
	for _, file := range []string{css, script} {
		want, err := layouts.ReadFile("templates/" + filepath.Base(file))
		check(t, err)
		if !bytes.Equal(readFile(t, file), want) {
			t.Fatal(file)
		}
	}
}
