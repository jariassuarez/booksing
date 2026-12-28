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

func TestLibraryName(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(input, "one.cbz"), authorComic(t, "Ian & Ana", "Sun"), 0600))
	args := []string{"-input", input, "-output", output, "-lang", "en"}
	var log bytes.Buffer
	runWith := func(extra ...string) {
		t.Helper()
		log.Reset()
		check(t, run(append(args, extra...), &log))
	}
	runWith()
	state := readCatalog(t, output)
	book := state.Books[state.Files["one.cbz"].Hash]
	forName := func(name string) {
		t.Helper()
		for path, label := range map[string]string{
			"index.html": "Library", "authors.html": "Authors", "folders.html": "Folders", "report.html": "Import report",
			authorPath(book.Author): "Ian &amp; Ana", book.Detail.Path: "Sun",
		} {
			page := string(readFile(t, filepath.Join(output, path)))
			if !strings.Contains(page, "<header><strong>"+name+"</strong>") ||
				!strings.Contains(page, "<title>"+label+" · "+name+"</title>") {
				t.Errorf("missing header or title in %s for %q", path, name)
			}
		}
	}
	forName("Booksing")
	runWith("-name", "  Mi colección + A & <B>  ")
	if !strings.Contains(log.String(), "1 reused") {
		t.Fatal(log.String())
	}
	forName("Mi colección &#43; A &amp; &lt;B&gt;")
	runWith("-name", "  ")
	forName("Mi colección &#43; A &amp; &lt;B&gt;")
	runWith("-audit")
	runWith("-name", "Booksing")
	forName("Booksing")
}

func TestManualPageText(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	put := func(file, title string) {
		t.Helper()
		check(t, os.WriteFile(filepath.Join(input, file), authorComic(t, "Ana + Leo", title), 0600))
	}
	put("a.cbz", "Sea & Sky")
	opt := options{input: input, output: output, libraryName: "A+B <books>", lang: "en"}
	check(t, generate(opt, io.Discard))
	opt.libraryName = ""
	state := readCatalog(t, output)
	b := state.Books[state.Files["a.cbz"].Hash]
	path := func(p string) string { return filepath.Join(output, p) }
	edited := map[string]string{
		"index.html": "<title>Summer reading</title>", "report.html": "<title>Review</title>",
		"authors.html": "<strong>People</strong>", authorPath(b.Author): "<strong>Writers</strong>",
		"folders.html": "<strong>Collections</strong>",
		b.Detail.Path:  "<strong>Collection &amp; Co.</strong>",
	}
	for p, change := range edited {
		page := string(readFile(t, path(p)))
		if strings.HasPrefix(change, "<title>") {
			page = titleText.ReplaceAllLiteralString(page, change)
		} else {
			page = headerText.ReplaceAllLiteralString(page, "<header>"+change)
		}
		check(t, os.WriteFile(path(p), []byte(page), 0600))
	}
	manifest := readFile(t, path(catalogManifest))
	opt.audit = true
	check(t, generate(opt, io.Discard))
	if !bytes.Equal(manifest, readFile(t, path(catalogManifest))) {
		t.Fatal("audit changed the manifest")
	}
	put("b.cbz", "Moon")
	opt.audit, opt.lang = false, "es"
	check(t, generate(opt, io.Discard))
	opt.audit = true
	check(t, generate(opt, io.Discard))
	for p, change := range edited {
		if !bytes.Contains(readFile(t, path(p)), []byte(change)) {
			t.Errorf("%s lost %s", p, change)
		}
	}
	index := string(readFile(t, path("index.html")))
	if !strings.Contains(index, "Moon") || !strings.Contains(index, "<h1>Biblioteca</h1>") {
		t.Fatal("shelf was not updated")
	}

	opt.audit, opt.libraryName = false, "New name"
	check(t, generate(opt, io.Discard))
	for p := range edited {
		page := string(readFile(t, path(p)))
		if !strings.Contains(page, "<strong>New name</strong>") || !strings.Contains(page, " · New name</title>") {
			t.Errorf("rename did not update %s", p)
		}
	}
	opt.audit = true
	check(t, generate(opt, io.Discard))
}

func TestPageEditsProtectOtherContent(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := options{input: input, output: output}
	check(t, generate(opt, io.Discard))
	index := filepath.Join(output, "index.html")
	page := string(readFile(t, index))
	for _, changed := range []string{
		strings.ReplaceAll(page, "Booksing", "<em>New</em>"),
		strings.ReplaceAll(page, "Booksing", "New") + "other change",
		strings.ReplaceAll(page, "authors.html", "another.html"),
	} {
		check(t, os.WriteFile(index, []byte(changed), 0600))
		for _, audit := range []bool{true, false} {
			opt.audit = audit
			if generate(opt, io.Discard) == nil || string(readFile(t, index)) != changed {
				t.Fatal("undetected or overwritten change")
			}
		}
	}
	opt.repair = true
	check(t, generate(opt, io.Discard))
	if string(readFile(t, index)) != page {
		t.Fatal("repair did not restore the page")
	}
}

func TestUpgradeLinkedCatalog(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := options{input: input, output: output}
	check(t, os.WriteFile(filepath.Join(input, "a.cbz"), authorComic(t, "A", "B"), 0600))
	check(t, generate(opt, io.Discard))
	state := readCatalog(t, output)
	// Version 1 receipts pointed into books/ and had no saved library name.
	state.Version, state.LibraryName = 1, ""
	rec := state.Files["a.cbz"]
	rec.Path = "legacy.cbz"
	state.Files["a.cbz"] = rec
	book := state.Books[rec.Hash]
	book.Path = "books/legacy.cbz"
	state.Books[rec.Hash] = book
	data, err := json.Marshal(state)
	check(t, err)
	check(t, os.WriteFile(filepath.Join(output, catalogManifest), data, 0600))
	check(t, os.Mkdir(filepath.Join(output, "books"), 0700))
	copyPath := filepath.Join(output, book.Path)
	check(t, os.WriteFile(copyPath, []byte("private legacy copy"), 0600))
	index := filepath.Join(output, "index.html")
	check(t, os.WriteFile(index, bytes.ReplaceAll(readFile(t, index), []byte("Booksing"), []byte("My books")), 0600))
	check(t, generate(opt, io.Discard))
	state = readCatalog(t, output)
	if state.Version != catalogVersion || state.Books[rec.Hash].Path != "a.cbz" || !bytes.Contains(readFile(t, index), []byte("My books")) {
		t.Fatal("expected upgraded source links and preserved text")
	}
	opt.audit = true
	check(t, generate(opt, io.Discard))
	if string(readFile(t, copyPath)) != "private legacy copy" {
		t.Fatal("old copy changed")
	}
}
