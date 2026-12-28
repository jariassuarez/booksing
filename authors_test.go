package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/comic"
)

func authorComic(t *testing.T, name, title string) []byte {
	t.Helper()
	info, err := xml.Marshal(comic.Info{Title: title, Writer: name})
	check(t, err)
	return makeZIP(t, []testEntry{{"ComicInfo.xml", info}, {"page.png", pageImage(t, 3)}})
}

func TestAuthorDirectory(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := options{input: input, output: output, lang: "es"}
	add := func(file, name, title string) {
		t.Helper()
		check(t, os.WriteFile(filepath.Join(input, file), authorComic(t, name, title), 0444))
	}
	read := func(name string) string { return string(readFile(t, filepath.Join(output, name))) }
	add("1.cbz", "Ana", "Zorro")
	add("2.cbz", "Ana", "Árbol")
	add("3.cbz", "Ana María", "Cielo")
	add("4.cbz", "Ágata", "Norte")
	add("5.cbz", "Ñora", "Sur")
	add("6.cbz", "Nuria", "Este")
	add("7.cbz", "Olga", "Oeste")
	add("8.cbz", "", "Anónimo")
	add("9.cbz", "A & B", "Luz")
	add("duplicate.cbz", "Ana", "Zorro")
	check(t, generate(opt, io.Discard))
	index := read("index.html")
	if strings.Count(index, `class="card"`) != 9 || !strings.Contains(index, `href="index.html" aria-current="page">Todos los libros`) || !strings.Contains(index, `href="authors.html">Autores`) {
		t.Fatal("expected all books by default and an Authors toolbar link")
	}
	directory := read("authors.html")
	last := -1
	for _, name := range []string{"Ágata", "Ana", "Ana María", "Autor desconocido", "Nuria", "Ñora", "Olga"} {
		position := strings.Index(directory, "<span>"+name+"</span>")
		if position <= last {
			t.Fatalf("missing or misplaced author %q", name)
		}
		last = position
	}
	if !strings.Contains(directory, "A &amp; B") || !strings.Contains(directory, "<h2>Ñ</h2>") ||
		!strings.Contains(directory, `href="`+authorPath("Ana")+`"><span>Ana</span><small>2 libros`) {
		t.Fatal("missing author link, initials, count or escaped credit")
	}
	ana := read(authorPath("Ana"))
	if strings.Count(ana, `class="card"`) != 2 || strings.Contains(ana, "Cielo") ||
		!strings.Contains(ana, "<h3>Árbol</h3>") || strings.Index(ana, "Árbol") >= strings.Index(ana, "Zorro") {
		t.Fatal("author page should show exactly Ana's books in title order")
	}
	var state catalogState
	check(t, json.Unmarshal([]byte(read(catalogManifest)), &state))
	b := state.Books[state.Files["1.cbz"].Hash]
	for _, link := range []string{b.CoverPath, b.Detail.Path, "index.html", "authors.html"} {
		if !strings.Contains(ana, `"../`+link+`"`) {
			t.Fatalf("missing relative link to %s", link)
		}
	}
	if !strings.Contains(read(b.Detail.Path), `href="../`+authorPath("Ana")+`"`) {
		t.Fatal("book byline should link to the author")
	}
	if authorPath("ANA") != authorPath("Ana") || authorPath("Ágata") != authorPath("A\u0301gata") || authorPath("Ágata") == authorPath("Agata") {
		t.Fatal("author normalization")
	}
}

func TestAuthorUpdatesAndRepair(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := options{input: input, output: output, lang: "en"}
	path := func(name string) string { return filepath.Join(output, name) }
	var log bytes.Buffer
	run := func(reused int) {
		t.Helper()
		log.Reset()
		check(t, generate(opt, &log))
		if !strings.Contains(log.String(), fmt.Sprintf("%d reused", reused)) {
			t.Fatal(log.String())
		}
	}
	put := func(file, name, title string) {
		t.Helper()
		check(t, os.WriteFile(filepath.Join(input, file), authorComic(t, name, title), 0600))
	}
	put("a.cbz", "Ava", "One")
	put("b.cbz", "Ben", "Two")
	run(0)
	ava, ben := path(authorPath("Ava")), path(authorPath("Ben"))
	info, err := os.Stat(ben)
	check(t, err)
	put("c.cbz", "Ava", "Three")
	run(2)
	unchanged, err := os.Stat(ben)
	check(t, err)
	if !os.SameFile(info, unchanged) || !bytes.Contains(readFile(t, ava), []byte("<h3>Three</h3>")) {
		t.Fatal("unaffected author page replaced or new book missing")
	}
	check(t, os.Remove(filepath.Join(input, "a.cbz")))
	run(2)
	if bytes.Contains(readFile(t, ava), []byte("<h3>One</h3>")) {
		t.Fatal("removed title still listed")
	}
	check(t, os.Remove(filepath.Join(input, "c.cbz")))
	run(1)
	if bytes.Contains(readFile(t, path("authors.html")), []byte("<span>Ava</span>")) {
		t.Fatal("retired author still listed")
	}
	put("d.cbz", "Ava", "Four")
	run(1)
	if !bytes.Contains(readFile(t, ava), []byte("<h3>Four</h3>")) {
		t.Fatal("reappearing author not updated")
	}
	check(t, os.WriteFile(ava, []byte("my edits"), 0600))
	check(t, os.Remove(path("authors.html")))
	opt.audit = true
	if generate(opt, io.Discard) == nil || string(readFile(t, ava)) != "my edits" {
		t.Fatal("audit should detect and preserve modified author output")
	}
	opt.audit, opt.repair = false, true
	run(2)
	opt.audit, opt.repair = true, false
	check(t, generate(opt, io.Discard))
	backups, err := filepath.Glob(path("preserved-*/*"))
	check(t, err)
	if len(backups) != 1 || string(readFile(t, backups[0])) != "my edits" || !bytes.Contains(readFile(t, path("authors.html")), []byte("Authors")) {
		t.Fatal("repair should keep modified files and restore the author directory")
	}
}

// A shelf must link every book exactly once, including entries serialized
// for later pages. Verify the JSON independently of the visible markup.
func checkShelf(t testing.TB, output, path, prefix string, books map[string]catalogItem) {
	t.Helper()
	data := string(readFile(t, filepath.Join(output, path)))
	if strings.Count(data, `class="card"`) != min(shelfPageSize, len(books)) ||
		!strings.Contains(data, `src="`+prefix+`assets/booksing.js"`) ||
		!strings.Contains(data, `href="`+prefix+`assets/catalog.css"`) {
		t.Fatal("invalid first page or missing shared resources", path)
	}
	first, rest, more := strings.Cut(data, `<script type="application/json" id="more-books">`)
	if more != (len(books) > shelfPageSize) {
		t.Fatal("invalid shelf pagination", path)
	}
	later := make(map[string]shelfRecord)
	if more {
		raw, _, _ := strings.Cut(rest, "</script>")
		var records []shelfRecord
		check(t, json.Unmarshal([]byte(raw), &records))
		if len(records) != len(books)-shelfPageSize {
			t.Fatal("missing records", path)
		}
		for _, record := range records {
			later[record.Href] = record
		}
	}
	for _, book := range books {
		href := prefix + book.Detail.Path
		count := strings.Count(first, `href="`+href+`"`)
		if r, ok := later[href]; ok {
			count++
			if r.Title != book.Title || r.Data.Kind != book.Format || r.Data.Size != book.Size ||
				strings.Join(r.Data.Folders, "\n") != strings.Join(book.Folders, "\n") ||
				book.HasCover && r.Cover != prefix+book.CoverPath {
				t.Fatal("missing metadata for", href)
			}
		}
		if count != 1 {
			t.Fatal("incorrect shelf membership for", href)
		}
	}
}

func TestLargeShelf(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	for i := 0; i < shelfPageSize+3; i++ {
		title := fmt.Sprintf("Story %03d", i)
		if i == shelfPageSize {
			title = "Z </script><script>unexpected()</script>"
		}
		check(t, os.WriteFile(filepath.Join(input, fmt.Sprintf("%d.cbz", i)), authorComic(t, "Ana", title), 0600))
	}
	check(t, generate(options{input: input, output: output}, io.Discard))
	state := readCatalog(t, output)
	if len(state.Books) != shelfPageSize+3 {
		t.Fatal(len(state.Books))
	}
	checkShelf(t, output, "index.html", "", state.Books)
	checkShelf(t, output, authorPath("Ana"), "../", state.Books)
}
