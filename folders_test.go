package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

// Read the attributes as a browser would, including HTML entity decoding.
func checkFolderFields(t *testing.T, data []byte, want []string) {
	t.Helper()
	doc, err := html.Parse(bytes.NewReader(data))
	check(t, err)
	count := 0
	for node := range doc.Descendants() {
		for _, attr := range node.Attr {
			if attr.Key != "data-folders" {
				continue
			}
			var got []string
			check(t, json.Unmarshal([]byte(attr.Val), &got))
			if !slices.Equal(got, want) {
				t.Fatalf("folders %q, want %q", got, want)
			}
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one unique item, got %d", count)
	}
}

func TestCatalogFolders(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := options{input: input, output: output, lang: "en"}
	pdf := pdfStreams("Atlas", "BT /F1 10 Tf 8 180 Td (Chapter one) Tj ET")
	add := func(name string) string {
		t.Helper()
		path := filepath.Join(input, filepath.FromSlash(name))
		check(t, os.MkdirAll(filepath.Dir(path), 0755))
		check(t, os.WriteFile(path, pdf, 0600))
		return path
	}
	read := func(name string) []byte { return readFile(t, filepath.Join(output, name)) }
	run := func(want ...string) catalogItem {
		t.Helper()
		check(t, generate(opt, io.Discard))
		state := readCatalog(t, output)
		item := state.Books[state.Files[filepath.Join("COMICS", "Marvel", "a.pdf")].Hash]
		if len(state.Books) != 1 || !slices.Equal(item.Folders, want) {
			t.Fatalf("got %d items with folders %q, want %q", len(state.Books), item.Folders, want)
		}
		for _, name := range []string{"index.html", authorPath(item.Author), "pdf-search.html"} {
			page := read(name)
			checkFolderFields(t, page, want)
			if !bytes.Contains(page, []byte(`<details id="options">`)) || !bytes.Contains(page, []byte(`id="folder"`)) {
				t.Errorf("missing folder filter on %s", name)
			}
		}
		return item
	}
	primary := add("COMICS/Marvel/a.pdf")
	add("COMICS/Marvel/b.pdf")
	item := run("COMICS/Marvel")
	before, err := os.Stat(filepath.Join(output, item.PDFText.Path))
	check(t, err)
	root := add("root.pdf")
	other := add("LITERATURE/A+B #1 & más/notes.pdf")
	item = run(".", "COMICS/Marvel", "LITERATURE/A+B #1 & más")
	detail := string(read(item.Detail.Path))
	checkOriginalLink(t, detail, primary)
	var crumbs []string
	doc, err := html.Parse(strings.NewReader(detail))
	check(t, err)
	for node := range doc.Descendants() {
		for _, attr := range node.Attr {
			if attr.Key == "href" && strings.HasPrefix(attr.Val, "../index.html#folder=") {
				query, err := url.ParseQuery(strings.TrimPrefix(attr.Val, "../index.html#"))
				check(t, err)
				crumbs = append(crumbs, query.Get("folder"))
			}
		}
	}
	if !slices.Equal(crumbs, []string{".", "COMICS", "COMICS/Marvel", "LITERATURE", "LITERATURE/A+B #1 & más"}) {
		t.Fatal(crumbs)
	}
	check(t, os.Remove(root))
	check(t, os.Remove(other))
	item = run("COMICS/Marvel")
	if bytes.Contains(read(item.Detail.Path), []byte("LITERATURE")) {
		t.Fatal("duplicate folder survived removal")
	}
	after, err := os.Stat(filepath.Join(output, item.PDFText.Path))
	check(t, err)
	if !os.SameFile(before, after) {
		t.Fatal("folder changes replaced the text index")
	}
	opt.audit = true
	check(t, generate(opt, io.Discard))
}

func TestUpgradeFolderMetadata(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	add := func(folder, name string) {
		check(t, os.MkdirAll(filepath.Join(input, folder), 0755))
		check(t, os.WriteFile(filepath.Join(input, folder, name), makeZIP(t, comicEntries(t)), 0600))
	}
	add("A", "first.cbz")
	add("B", "second.cbz")
	opt := options{input: input, output: output}
	check(t, generate(opt, io.Discard))
	state := readCatalog(t, output)
	// Version 2 catalogs can have complete receipts but no folder list.
	for key, item := range state.Books {
		item.Folders = nil
		state.Books[key] = item
	}
	raw, err := json.Marshal(state)
	check(t, err)
	check(t, os.WriteFile(filepath.Join(output, catalogManifest), raw, 0600))
	var log bytes.Buffer
	check(t, generate(opt, &log))
	got := readCatalog(t, output)
	if !strings.Contains(log.String(), "2 reused") || len(got.Books) != 1 {
		t.Fatal(log.String())
	}
	for _, item := range got.Books {
		if !slices.Equal(item.Folders, []string{"A", "B"}) {
			t.Fatal(item.Folders)
		}
	}
	index := string(readFile(t, filepath.Join(output, "index.html")))
	for _, id := range []string{"author", "folder", "format", "publisher", "language", "series", "sort", "reset"} {
		if !strings.Contains(index, `id="`+id+`"`) {
			t.Errorf("missing %s option", id)
		}
	}
}
