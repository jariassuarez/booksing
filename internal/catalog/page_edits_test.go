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
)

func TestLibraryName(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	testutil.Check(t, os.WriteFile(filepath.Join(input, "one.cbz"), authorComic(t, "Ian & Ana", "Sun"), 0600))
	args := []string{"-input", input, "-output", output, "-lang", "en"}
	var log bytes.Buffer
	runWith := func(extra ...string) {
		t.Helper()
		log.Reset()
		testutil.Check(t, RunCLI(append(args, extra...), &log))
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
			page := string(testutil.ReadFile(t, filepath.Join(output, path)))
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
		testutil.Check(t, os.WriteFile(filepath.Join(input, file), authorComic(t, "Ana + Leo", title), 0600))
	}
	put("a.cbz", "Sea & Sky")
	opt := Options{Input: input, Output: output, LibraryName: "A+B <books>", Lang: "en"}
	testutil.Check(t, Generate(opt, io.Discard))
	opt.LibraryName = ""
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
		page := string(testutil.ReadFile(t, path(p)))
		if strings.HasPrefix(change, "<title>") {
			page = titleText.ReplaceAllLiteralString(page, change)
		} else {
			page = headerText.ReplaceAllLiteralString(page, "<header>"+change)
		}
		testutil.Check(t, os.WriteFile(path(p), []byte(page), 0600))
	}
	manifest := testutil.ReadFile(t, path(catalogManifest))
	opt.Audit = true
	testutil.Check(t, Generate(opt, io.Discard))
	if !bytes.Equal(manifest, testutil.ReadFile(t, path(catalogManifest))) {
		t.Fatal("audit changed the manifest")
	}
	put("b.cbz", "Moon")
	opt.Audit, opt.Lang = false, "es"
	testutil.Check(t, Generate(opt, io.Discard))
	opt.Audit = true
	testutil.Check(t, Generate(opt, io.Discard))
	for p, change := range edited {
		if !bytes.Contains(testutil.ReadFile(t, path(p)), []byte(change)) {
			t.Errorf("%s lost %s", p, change)
		}
	}
	index := string(testutil.ReadFile(t, path("index.html")))
	if !strings.Contains(index, "Moon") || !strings.Contains(index, "<h1>Biblioteca</h1>") {
		t.Fatal("shelf was not updated")
	}

	opt.Audit, opt.LibraryName = false, "New name"
	testutil.Check(t, Generate(opt, io.Discard))
	for p := range edited {
		page := string(testutil.ReadFile(t, path(p)))
		if !strings.Contains(page, "<strong>New name</strong>") || !strings.Contains(page, " · New name</title>") {
			t.Errorf("rename did not update %s", p)
		}
	}
	opt.Audit = true
	testutil.Check(t, Generate(opt, io.Discard))
}

func TestPageEditsProtectOtherContent(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := Options{Input: input, Output: output}
	testutil.Check(t, Generate(opt, io.Discard))
	index := filepath.Join(output, "index.html")
	page := string(testutil.ReadFile(t, index))
	for _, changed := range []string{
		strings.ReplaceAll(page, "Booksing", "<em>New</em>"),
		strings.ReplaceAll(page, "Booksing", "New") + "other change",
		strings.ReplaceAll(page, "authors.html", "another.html"),
	} {
		testutil.Check(t, os.WriteFile(index, []byte(changed), 0600))
		for _, audit := range []bool{true, false} {
			opt.Audit = audit
			if Generate(opt, io.Discard) == nil || string(testutil.ReadFile(t, index)) != changed {
				t.Fatal("undetected or overwritten change")
			}
		}
	}
	opt.Repair = true
	testutil.Check(t, Generate(opt, io.Discard))
	if string(testutil.ReadFile(t, index)) != page {
		t.Fatal("repair did not restore the page")
	}
}

func TestUpgradeLinkedCatalog(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := Options{Input: input, Output: output}
	testutil.Check(t, os.WriteFile(filepath.Join(input, "a.cbz"), authorComic(t, "A", "B"), 0600))
	testutil.Check(t, Generate(opt, io.Discard))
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
	testutil.Check(t, err)
	testutil.Check(t, os.WriteFile(filepath.Join(output, catalogManifest), data, 0600))
	testutil.Check(t, os.Mkdir(filepath.Join(output, "books"), 0700))
	copyPath := filepath.Join(output, book.Path)
	testutil.Check(t, os.WriteFile(copyPath, []byte("private legacy copy"), 0600))
	index := filepath.Join(output, "index.html")
	testutil.Check(t, os.WriteFile(index, bytes.ReplaceAll(testutil.ReadFile(t, index), []byte("Booksing"), []byte("My books")), 0600))
	testutil.Check(t, Generate(opt, io.Discard))
	state = readCatalog(t, output)
	if state.Version != catalogVersion || state.Books[rec.Hash].Path != "a.cbz" || !bytes.Contains(testutil.ReadFile(t, index), []byte("My books")) {
		t.Fatal("expected upgraded source links and preserved text")
	}
	opt.Audit = true
	testutil.Check(t, Generate(opt, io.Discard))
	if string(testutil.ReadFile(t, copyPath)) != "private legacy copy" {
		t.Fatal("old copy changed")
	}
}
