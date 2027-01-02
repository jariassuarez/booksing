package catalog

import (
	"bytes"
	"encoding/json"
	"io"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/testutil"
	"golang.org/x/net/html"
)

// Read the attributes as a browser would, including HTML entity decoding.
func checkFolderFields(t *testing.T, data []byte, want []string) {
	t.Helper()
	doc, err := html.Parse(bytes.NewReader(data))
	testutil.Check(t, err)
	count := 0
	for node := range doc.Descendants() {
		for _, attr := range node.Attr {
			if attr.Key != "data-folders" {
				continue
			}
			var got []string
			testutil.Check(t, json.Unmarshal([]byte(attr.Val), &got))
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
	opt := Options{Input: input, Output: output, Lang: "en"}
	pdf := testutil.PDFStreams("Atlas", "BT /F1 10 Tf 8 180 Td (Chapter one) Tj ET")
	add := func(name string) string {
		t.Helper()
		path := filepath.Join(input, filepath.FromSlash(name))
		testutil.Check(t, os.MkdirAll(filepath.Dir(path), 0755))
		testutil.Check(t, os.WriteFile(path, pdf, 0600))
		return path
	}
	read := func(name string) []byte { return testutil.ReadFile(t, filepath.Join(output, name)) }
	run := func(want ...string) catalogItem {
		t.Helper()
		testutil.Check(t, Generate(opt, io.Discard))
		state := readCatalog(t, output)
		item := state.Books[state.Files[filepath.Join("COMICS", "Marvel", "a.pdf")].Hash]
		if len(state.Books) != 1 || !slices.Equal(item.Folders, want) {
			t.Fatalf("got %d items with folders %q, want %q", len(state.Books), item.Folders, want)
		}
		for _, name := range []string{"index.html", authorPath(item.Author), "pdf-search.html"} {
			page := read(name)
			checkFolderFields(t, page, want)
			if !bytes.Contains(page, []byte(`<details id="options">`)) || !bytes.Contains(page, []byte(`id="folder-tree"`)) ||
				!bytes.Contains(page, []byte(`name="folder" value="COMICS/Marvel"><span>Marvel</span>`)) {
				t.Errorf("missing folder filter on %s", name)
			}
		}
		return item
	}
	primary := add("COMICS/Marvel/a.pdf")
	add("COMICS/Marvel/b.pdf")
	item := run("COMICS/Marvel")
	before, err := os.Stat(filepath.Join(output, item.PDFText.Path))
	testutil.Check(t, err)
	root := add("root.pdf")
	other := add("LITERATURE/A+B #1 & más/notes.pdf")
	item = run(".", "COMICS/Marvel", "LITERATURE/A+B #1 & más")
	detail := string(read(item.Detail.Path))
	checkOriginalLink(t, detail, output, primary)
	var crumbs []string
	doc, err := html.Parse(strings.NewReader(detail))
	testutil.Check(t, err)
	for node := range doc.Descendants() {
		for _, attr := range node.Attr {
			if attr.Key == "href" && strings.HasPrefix(attr.Val, "../index.html#folder=") {
				query, err := url.ParseQuery(strings.TrimPrefix(attr.Val, "../index.html#"))
				testutil.Check(t, err)
				crumbs = append(crumbs, query.Get("folder"))
			}
		}
	}
	if !slices.Equal(crumbs, []string{".", "COMICS", "COMICS/Marvel", "LITERATURE", "LITERATURE/A+B #1 & más"}) {
		t.Fatal(crumbs)
	}
	testutil.Check(t, os.Remove(root))
	testutil.Check(t, os.Remove(other))
	item = run("COMICS/Marvel")
	if bytes.Contains(read(item.Detail.Path), []byte("LITERATURE")) {
		t.Fatal("duplicate folder survived removal")
	}
	after, err := os.Stat(filepath.Join(output, item.PDFText.Path))
	testutil.Check(t, err)
	if !os.SameFile(before, after) {
		t.Fatal("folder changes replaced the text index")
	}
	opt.Audit = true
	testutil.Check(t, Generate(opt, io.Discard))
}

func TestUpgradeFolderMetadata(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	add := func(folder, name string) {
		testutil.Check(t, os.MkdirAll(filepath.Join(input, folder), 0755))
		testutil.Check(t, os.WriteFile(filepath.Join(input, folder, name), testutil.MakeZIP(t, testutil.ComicEntries(t)), 0600))
	}
	add("A", "first.cbz")
	add("B", "second.cbz")
	opt := Options{Input: input, Output: output}
	testutil.Check(t, Generate(opt, io.Discard))
	state := readCatalog(t, output)
	// Version 2 catalogs can have complete receipts but no folder list.
	state.FolderDirectory = artifact{}
	testutil.Check(t, os.Remove(filepath.Join(output, "folders.html")))
	for key, item := range state.Books {
		item.Folders = nil
		state.Books[key] = item
	}
	raw, err := json.Marshal(state)
	testutil.Check(t, err)
	testutil.Check(t, os.WriteFile(filepath.Join(output, catalogManifest), raw, 0600))
	var log bytes.Buffer
	testutil.Check(t, Generate(opt, &log))
	got := readCatalog(t, output)
	if !strings.Contains(log.String(), "2 reused") || len(got.Books) != 1 {
		t.Fatal(log.String())
	}
	for _, item := range got.Books {
		if !slices.Equal(item.Folders, []string{"A", "B"}) {
			t.Fatal(item.Folders)
		}
	}
	index := string(testutil.ReadFile(t, filepath.Join(output, "index.html")))
	if got.FolderDirectory.Path != "folders.html" || !strings.Contains(index, `href="folders.html">Carpetas`) {
		t.Fatal("missing folder directory after upgrade")
	}
	for _, id := range []string{"author", "folder", "format", "publisher", "language", "series", "sort", "reset"} {
		if !strings.Contains(index, `id="`+id+`"`) {
			t.Errorf("missing %s option", id)
		}
	}
}

func TestFolderDirectory(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := Options{Input: input, Output: output, Lang: "en"}
	add := func(path, title string) {
		t.Helper()
		file := filepath.Join(input, filepath.FromSlash(path))
		testutil.Check(t, os.MkdirAll(filepath.Dir(file), 0755))
		testutil.Check(t, os.WriteFile(file, authorComic(t, "Ana", title), 0600))
	}
	add("LITERATURE/BOOKS/a.cbz", "Atlas")
	add("LITERATURE/BOOKS/copy.cbz", "Atlas")
	add("LITERATURE/EPUB/a.cbz", "Atlas")
	add("LITERATURE/BOOKS/Volume 2/b.cbz", "Moon")
	add("SCIENCE/BOOKS/c.cbz", "Stars")
	add("root.cbz", "Home")
	testutil.Check(t, Generate(opt, io.Discard))
	state := readCatalog(t, output)
	file := filepath.Join(output, "folders.html")
	page := testutil.ReadFile(t, file)
	if !bytes.Contains(page, []byte(`href="folders.html" aria-current="page">Folders`)) ||
		!bytes.Contains(page, []byte(`<span>LITERATURE</span><small>2 books</small>`)) {
		t.Fatal("missing folder navigation or incorrect distinct parent count")
	}
	attr := func(n *html.Node, key string) string {
		for _, a := range n.Attr {
			if a.Key == key {
				return a.Val
			}
		}
		return ""
	}
	doc, err := html.Parse(bytes.NewReader(page))
	testutil.Check(t, err)
	links := make(map[string]string)
	for node := range doc.Descendants() {
		if attr(node, "class") != "book-link" {
			continue
		}
		var parts []string
		for parent := range node.Ancestors() {
			if parent.Data == "details" {
				parts = append(parts, attr(parent.Parent, "data-path"))
			}
		}
		if len(parts) == 0 || !slices.Equal(parts, folderAncestors(parts[0])) {
			t.Fatalf("incorrect nesting %q", parts)
		}
		if links[parts[0]] != "" {
			t.Fatal("duplicate book within a folder", parts[0])
		}
		links[parts[0]] = attr(node, "href")
	}
	want := make(map[string]string)
	for _, book := range state.Books {
		for _, path := range book.Folders {
			want[path] = book.Detail.Path
		}
		if !bytes.Contains(testutil.ReadFile(t, filepath.Join(output, book.Detail.Path)), []byte(`href="../folders.html"`)) {
			t.Fatal("missing folder navigation on book page")
		}
	}
	if len(links) != 5 || !maps.Equal(links, want) {
		t.Fatalf("unexpected folder membership %v", links)
	}
	testutil.Check(t, os.WriteFile(file, []byte("my edits"), 0600))
	opt.Audit = true
	if Generate(opt, io.Discard) == nil || string(testutil.ReadFile(t, file)) != "my edits" {
		t.Fatal("audit must report and preserve folder edits")
	}
	opt.Audit, opt.Repair = false, true
	testutil.Check(t, Generate(opt, io.Discard))
	if !bytes.Equal(page, testutil.ReadFile(t, file)) {
		t.Fatal("repair did not restore the folder directory")
	}
}

func folderAncestors(path string) []string {
	paths := []string{path}
	for strings.Contains(path, "/") {
		path = path[:strings.LastIndexByte(path, '/')]
		paths = append(paths, path)
	}
	return paths
}
