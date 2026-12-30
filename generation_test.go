package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPortableLibrary(t *testing.T) {
	parent := filepath.Join(t.TempDir(), "Library")
	check(t, os.Mkdir(parent, 0755))
	input := filepath.Join(parent, "Books + #1 %")
	output := filepath.Join(parent, "Catalog")
	check(t, os.Mkdir(input, 0755))
	name := "Vía & #1%.pdf"
	data := pdfStreams("Atlas", "BT /F1 10 Tf 8 180 Td (Chapter one) Tj ET")
	check(t, os.WriteFile(filepath.Join(input, name), data, 0600))
	opt := options{input: input, output: output, lang: "en"}
	check(t, generate(opt, io.Discard))
	old := readCatalog(t, output)
	item := old.Books[old.Files[name].Hash]
	index, err := os.Stat(filepath.Join(output, item.PDFText.Path))
	check(t, err)
	// A different mount point must not require the generator to run first.
	moved := filepath.Join(t.TempDir(), "Shared")
	check(t, os.Rename(parent, moved))
	opt.input = filepath.Join(moved, filepath.Base(input))
	opt.output = filepath.Join(moved, "Catalog")
	verify := func() {
		for _, page := range []string{item.Detail.Path, "pdf-search.html", "manage.html"} {
			html := string(readFile(t, filepath.Join(opt.output, page)))
			if strings.Contains(html, "file:/") || strings.Contains(html, parent) {
				t.Fatal("absolute path on", page)
			}
			if page != "manage.html" {
				checkOriginalLink(t, html, opt.output, filepath.Join(opt.input, name))
			}
		}
	}
	verify()
	before := readFile(t, filepath.Join(opt.output, catalogManifest))
	if generate(opt, io.Discard) == nil {
		t.Fatal("accepted a different input without explicit relocation")
	}
	opt.relocate = true
	newInput := filepath.Join(moved, "Other")
	check(t, os.Rename(opt.input, newInput))
	opt.input = newInput
	original := filepath.Join(newInput, name)
	check(t, os.WriteFile(original, bytes.Repeat([]byte("X"), len(data)), 0600))
	if generate(opt, io.Discard) == nil || !bytes.Equal(before, readFile(t, filepath.Join(opt.output, catalogManifest))) {
		t.Fatal("relocation accepted an incorrect source or changed the catalog")
	}
	check(t, os.WriteFile(original, data, 0600))
	check(t, generate(opt, io.Discard))
	verify()
	after, err := os.Stat(filepath.Join(opt.output, item.PDFText.Path))
	check(t, err)
	if !os.SameFile(index, after) || readCatalog(t, opt.output).Source != newInput {
		t.Fatal("did not preserve index or update source")
	}
	opt.relocate, opt.audit = false, true
	check(t, generate(opt, io.Discard))
}

func TestEPUBTextAndSeries(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	for _, volume := range []struct {
		name, title string
		number      float64
	}{
		{"a", "Zulu", 1}, {"b", "Interlude", 1.5}, {"c", "Alpha", 3}, {"d", "Beta", 3},
	} {
		body := `<html><head><title>Book</title></head><body><h1>Chapter One</h1><p>Café <b>con</b> leche.</p>
  <script>private script</script><style>private style</style><p>Second paragraph</p></body></html>`
		opf := fmt.Sprintf(`<package><metadata><title>%s</title><creator>A Person</creator><meta name="calibre:series" content="Series &amp; #1"/><meta name="calibre:series_index" content="%g"/></metadata><manifest><item id="c" href="chapter.xhtml"/></manifest><spine><itemref idref="c"/></spine></package>`, volume.title, volume.number)
		data := makeZIP(t, []testEntry{{"META-INF/container.xml", []byte(`<container><rootfiles><rootfile full-path="package.opf"/></rootfiles></container>`)}, {"package.opf", []byte(opf)}, {"chapter.xhtml", []byte(body)}})
		check(t, os.WriteFile(filepath.Join(input, volume.name+".epub"), data, 0600))
	}
	check(t, os.WriteFile(filepath.Join(input, "comic.cbz"), makeZIP(t, comicEntries(t)), 0600))
	opt := options{input: input, output: output, lang: "en"}
	check(t, generate(opt, io.Discard))
	opt.epubText = true
	check(t, generate(opt, io.Discard))
	state := readCatalog(t, output)
	get := func(name string) catalogItem { return state.Books[state.Files[name].Hash] }
	if len(get("comic.cbz").Images) != 0 {
		t.Fatal("EPUB option extracted comics")
	}
	a, b, c := get("a.epub"), get("b.epub"), get("c.epub")
	if a.EPUB == nil || a.EPUB.Text == nil || a.EPUB.Entries != 3 {
		t.Fatal(a.EPUB)
	}
	got := readTextLines(t, output, *a.EPUB.Text)
	if got[1] != "1\tChapter One\tCafé con leche." || strings.Contains(strings.Join(got, ""), "private") {
		t.Fatal(got)
	}
	page := string(readFile(t, filepath.Join(output, "series.html")))
	if !strings.Contains(page, "Possibly missing ·  #2") || !strings.Contains(page, "Conflicting volumes ·  #3") || strings.Index(page, "Zulu") >= strings.Index(page, "Alpha") || a.Navigation.Next != b.Detail.Path || b.Navigation.Next != c.Detail.Path || c.Navigation.Previous != b.Detail.Path {
		t.Fatal("wrong ordering, navigation or warnings", page)
	}
	search := string(readFile(t, filepath.Join(output, "pdf-search.html")))
	if !strings.Contains(search, a.EPUB.Text.Path) || !strings.Contains(search, `data-kind="epub"`) {
		t.Fatal("absent EPUB search entry")
	}
	check(t, os.Remove(filepath.Join(input, "b.epub")))
	check(t, generate(opt, io.Discard))
	state = readCatalog(t, output)
	if get("a.epub").Navigation.Next != c.Detail.Path {
		t.Fatal("stale navigation")
	}
	check(t, os.WriteFile(filepath.Join(output, a.EPUB.Text.Path), []byte("changed"), 0600))
	check(t, os.Remove(filepath.Join(output, "manage.html")))
	check(t, os.Remove(filepath.Join(output, "series.html")))
	opt.audit = true
	var log bytes.Buffer
	if generate(opt, &log) == nil || !strings.Contains(log.String(), "3 issue(s)") {
		t.Fatal(log.String())
	}
	opt.repair, opt.audit = true, false
	check(t, generate(opt, io.Discard))
	opt.repair, opt.audit = false, true
	check(t, generate(opt, io.Discard))
}

func TestCatalogCorrections(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	first := authorComic(t, "Ana", "Atlas")
	for name, data := range map[string][]byte{"a.cbz": first, "z.cbz": first, "other.cbz": authorComic(t, "Ana", "Moon")} {
		check(t, os.WriteFile(filepath.Join(input, name), data, 0600))
	}
	opt := options{input: input, output: output, lang: "en"}
	check(t, generate(opt, io.Discard))
	state := readCatalog(t, output)
	hash := state.Files["a.cbz"].Hash
	old := state.Books[hash]
	edits := filepath.Join(t.TempDir(), "edits.json")
	apply := func(change map[string]any, alias string) error {
		raw, err := json.Marshal(map[string]any{"Version": 1, "Books": map[string]any{hash: change}, "Aliases": map[string]string{"Ana": alias}})
		check(t, err)
		check(t, os.WriteFile(edits, raw, 0600))
		return run([]string{"-input", input, "-output", output, "-apply", edits}, io.Discard)
	}
	if apply(map[string]any{"Preferred": "other.cbz"}, "Jo") == nil || apply(map[string]any{}, "Ana") == nil {
		t.Fatal("unrelated original or alias cycle accepted")
	}
	check(t, apply(map[string]any{"Title": "Moon", "Author": "Jo", "Preferred": "z.cbz", "Series": "Test", "SeriesIndex": 3.5, "Language": "English", "Cover": pageImage(t, 99)}, "Jo"))
	check(t, generate(opt, io.Discard))
	state = readCatalog(t, output)
	b := state.Books[hash]
	if b.Title != "Moon" || b.Language != "en" || b.SeriesIndex != 3.5 || b.Path != "z.cbz" || b.CoverPath == old.CoverPath || b.FirstSeen != old.FirstSeen || b.Base == nil {
		t.Fatal(b)
	}
	if state.Books[state.Files["other.cbz"].Hash].Author != "Jo" {
		t.Fatal("alias not applied")
	}
	checkOriginalLink(t, string(readFile(t, filepath.Join(output, b.Detail.Path))), output, filepath.Join(input, "z.cbz"))
	if !bytes.Contains(readFile(t, filepath.Join(output, "manage.html")), []byte(`"Similar":["title:`)) {
		t.Fatal("missing possible editions")
	}
	check(t, os.Remove(filepath.Join(output, b.CoverPath)))
	opt.repair = true
	check(t, generate(opt, io.Discard))
	opt.repair = false
	check(t, os.Remove(filepath.Join(input, "z.cbz")))
	check(t, generate(opt, io.Discard))
	if readCatalog(t, output).Books[hash].Path != "a.cbz" {
		t.Fatal("missing duplicate fallback")
	}
	check(t, apply(map[string]any{"Reset": true}, ""))
	b = readCatalog(t, output).Books[hash]
	if b.Title != old.Title || b.Author != old.Author || b.CoverPath != old.CoverPath || !bytes.Equal(first, readFile(t, filepath.Join(input, "a.cbz"))) {
		t.Fatal("reset failed or original changed")
	}
	opt.audit = true
	check(t, generate(opt, io.Discard))
}

func TestChangeReportAndCancel(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	opt := options{input: in, output: out, lang: "en", workers: 1, exclude: []string{"Skip"}}
	add := func(name, title string) {
		check(t, os.WriteFile(filepath.Join(in, name), authorComic(t, "Ana", title), 0600))
	}
	check(t, os.Mkdir(filepath.Join(in, "Skip"), 0755))
	add("Skip/ignore.cbz", "Hidden")
	add("m.cbz", "Moved")
	add("r.cbz", "Removed")
	add("u.cbz", "Original")
	check(t, generate(opt, io.Discard))
	old := readCatalog(t, out)
	if len(old.Files) != 3 {
		t.Fatal("exclusions failed")
	}
	check(t, os.Rename(filepath.Join(in, "m.cbz"), filepath.Join(in, "renamed.cbz")))
	check(t, os.Remove(filepath.Join(in, "r.cbz")))
	add("u.cbz", "New content")
	add("new.cbz", "New")
	add("extra.cbz", "New")
	ancient := time.Unix(100000, 0)
	check(t, os.Chtimes(filepath.Join(in, "extra.cbz"), ancient, ancient))
	check(t, os.WriteFile(filepath.Join(in, "bad.cbz"), []byte("bad"), 0600))
	ctx, cancel := context.WithCancel(context.Background())
	opt.ctx = ctx
	opt.notify = func(p progress) {
		if p.total > 0 && p.current > 0 {
			cancel()
		}
	}
	defer cancel()
	before := readFile(t, filepath.Join(out, catalogManifest))
	if !errors.Is(generate(opt, io.Discard), context.Canceled) || !bytes.Equal(before, readFile(t, filepath.Join(out, catalogManifest))) {
		t.Fatal("cancelled scan changed library")
	}
	opt.ctx, opt.notify = nil, nil
	check(t, generate(opt, io.Discard))
	state := readCatalog(t, out)
	if state.Books[state.Files["renamed.cbz"].Hash].FirstSeen != old.Books[old.Files["m.cbz"].Hash].FirstSeen || state.Books[state.Files["extra.cbz"].Hash].FirstSeen <= ancient.UnixMilli() {
		t.Fatal("invalid discovery date")
	}
	report := string(readFile(t, filepath.Join(out, "report.html")))
	for _, name := range []string{"New books", "Updated files", "Removed books", "New duplicates", "Failed imports"} {
		if !strings.Contains(report, name+" <b>1</b>") {
			t.Fatal("unexpected report for", name, report)
		}
	}
	opt.retryRejected = true
	var log bytes.Buffer
	check(t, generate(opt, &log))
	if !strings.Contains(log.String(), "Rejected  bad.cbz") {
		t.Fatal(log.String())
	}
}
