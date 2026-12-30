package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testSearchBook(t *testing.T, paragraph string) []byte {
	t.Helper()
	return makeZIP(t, []testEntry{
		{"META-INF/container.xml", []byte(`<container><rootfiles><rootfile full-path="package.opf"/></rootfiles></container>`)},
		{"package.opf", []byte(`<package><metadata><title>Seasons</title><creator>A Person</creator><language>en</language></metadata><manifest><item id="c" href="chapter.xhtml"/><item id="img" properties="cover-image" href="cover.png"/></manifest><spine><itemref idref="c"/></spine></package>`)},
		{"cover.png", pageImage(t, 1)},
		{"chapter.xhtml", []byte("<html><body><p>" + paragraph + "</p></body></html>")},
	})
}

func TestRepairSettingsAndDetailUpgrade(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	check(t, os.Mkdir(filepath.Join(in, "Hidden"), 0700))
	for _, name := range []string{"one.epub", "Hidden/two.epub"} {
		check(t, os.WriteFile(filepath.Join(in, name), testSearchBook(t, name), 0600))
	}
	args := []string{"-input", in, "-output", out}
	check(t, run(append(args, "-epub-text", "-comic-pages", "-lang", "en", "-exclude", "Hidden", "-languages", "en,fr", "-max-size", "10000000"), io.Discard))
	first := readCatalog(t, out)
	key := first.Files["one.epub"].Hash
	item := first.Books[key]
	if item.EPUB == nil || item.SearchFilter == "" || len(first.Files) != 1 {
		t.Fatal("missing initial index or incorrect scope")
	}
	check(t, os.Remove(filepath.Join(out, "index.html")))
	check(t, run(append(args, "-repair"), io.Discard))
	repaired := readCatalog(t, out)
	if len(repaired.Files) != 1 || repaired.Policy != first.Policy || repaired.Language != "en" || !repaired.EPUBSearch || len(repaired.Settings.Excluded) != 1 {
		t.Fatal("repair changed the catalog settings")
	}
	check(t, run(append(args, "-audit"), io.Discard))
	// Simulate an existing, owned detail page with an older toolbar.
	page := filepath.Join(out, item.Detail.Path)
	previous := bytes.Replace(readFile(t, page), []byte("Edit and view copies"), []byte("Earlier toolbar"), 1)
	check(t, os.WriteFile(page, previous, 0600))
	item.SearchFilter = ""
	item.Detail.Digest = fmt.Sprintf("%x", sha256.Sum256(previous))
	repaired.Books[key] = item
	repaired.PageSignature = ""
	repaired.Settings = nil
	raw, err := json.Marshal(repaired)
	check(t, err)
	check(t, os.WriteFile(filepath.Join(out, catalogManifest), raw, 0600))
	check(t, run(append(args, "-repair"), io.Discard))
	migrated := readCatalog(t, out)
	if migrated.Books[key].SearchFilter == "" || migrated.Policy != first.Policy || len(migrated.Files) != 1 || !bytes.Contains(readFile(t, page), []byte("Edit and view copies")) {
		t.Fatal("legacy settings or detail migration failed")
	}
	check(t, run(append(args, "-audit"), io.Discard))
}

func TestCoverAndPresentationCache(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	check(t, os.WriteFile(filepath.Join(in, "one.epub"), testSearchBook(t, "Summer"), 0600))
	check(t, os.WriteFile(filepath.Join(in, "second.cbz"), makeZIP(t, comicEntries(t)), 0600))
	opt := options{input: in, output: out, lang: "en"}
	check(t, generate(opt, io.Discard))
	first := readCatalog(t, out)
	key := first.Files["one.epub"].Hash
	cover := first.Books[key].CoverDigest
	if cover == "" {
		t.Fatal("missing embedded cover")
	}
	edit := filepath.Join(t.TempDir(), "edit.json")
	raw, err := json.Marshal(editFile{Version: 1, Books: map[string]editPatch{key: {bookEdit: bookEdit{Cover: pageImage(t, 99)}}}})
	check(t, err)
	check(t, os.WriteFile(edit, raw, 0600))
	opt.apply = edit
	check(t, generate(opt, io.Discard))
	opt.apply = ""
	opt.epubText = true
	check(t, generate(opt, io.Discard))
	item := readCatalog(t, out).Books[key]
	if item.Base == nil || item.Base.CoverDigest != cover || item.CoverDigest == cover {
		t.Fatal("cover digest mixup")
	}
	index := filepath.Join(out, item.EPUB.Text.Path)
	before, err := os.Stat(index)
	check(t, err)
	opt.lang = "es"
	opt.comicPages = true
	var log bytes.Buffer
	check(t, generate(opt, &log))
	after, err := os.Stat(index)
	check(t, err)
	state := readCatalog(t, out)
	if !os.SameFile(before, after) || !strings.Contains(log.String(), "2 reused") || len(state.Books[first.Files["second.cbz"].Hash].Images) != 3 {
		t.Fatal(log.String())
	}
	opt.audit = true
	check(t, generate(opt, io.Discard))
}

func TestTrashAndCleanup(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	opt := options{input: in, output: out, lang: "en", epubText: true}
	check(t, os.Mkdir(filepath.Join(in, "Novels"), 0700))
	name := filepath.Join("Novels", "año.epub")
	path := filepath.Join(in, name)
	data := testSearchBook(t, "A summer day")
	check(t, os.WriteFile(path, data, 0600))
	check(t, generate(opt, io.Discard))
	state := readCatalog(t, out)
	hash := state.Files[name].Hash
	action := fileAction{Name: name, Hash: hash, Action: "trash"}
	check(t, action.perform(in, out, "en", nil))
	trash := maintenancePlan{dir: in}
	clean := maintenancePlan{dir: out, cleanup: true}
	ctx := context.Background()
	check(t, trash.preview(ctx))
	if len(trash.files) != 1 || trash.files[0].original != name || trash.files[0].info.Size() != int64(len(data)) {
		t.Fatal(trash.files)
	}
	check(t, os.WriteFile(path, []byte("unrelated"), 0600))
	if trash.restore(0) == nil || string(readFile(t, path)) != "unrelated" {
		t.Fatal("restore overwrote new file")
	}
	check(t, os.Remove(path))
	check(t, clean.preview(ctx))
	if len(clean.files) < 3 {
		t.Fatal(clean.files)
	}
	check(t, trash.restore(0))
	if !bytes.Equal(data, readFile(t, path)) {
		t.Fatal("restore changed file")
	}
	check(t, generate(opt, io.Discard))
	if clean.clean() == nil {
		t.Fatal("stale plan was accepted")
	}
	check(t, clean.preview(ctx))
	if len(clean.files) != 0 {
		t.Fatal("active outputs listed for cleanup")
	}
	check(t, action.perform(in, out, "en", nil))
	check(t, clean.preview(ctx))
	owned := state.Books[hash]
	detail := filepath.Join(out, owned.Detail.Path)
	sentinel := filepath.Join(out, "covers", strings.Repeat("a", 64)+".jpg")
	check(t, os.WriteFile(detail, []byte("my edit"), 0600))
	check(t, os.WriteFile(sentinel, []byte("untracked"), 0600))
	if clean.clean() == nil {
		t.Fatal("changed output was removed")
	}
	check(t, clean.preview(ctx))
	check(t, clean.clean())
	if string(readFile(t, detail)) != "my edit" || string(readFile(t, sentinel)) != "untracked" {
		t.Fatal("unrelated file modified")
	}
	if _, err := os.Stat(filepath.Join(out, owned.EPUB.Text.Path)); !os.IsNotExist(err) {
		t.Fatal("retired index retained")
	}
	check(t, trash.preview(ctx))
	if len(trash.files) != 1 || !bytes.Equal(readFile(t, filepath.Join(in, trash.files[0].path)), data) {
		t.Fatal("cleanup altered the trash")
	}
	opt.audit = true
	check(t, generate(opt, io.Discard))
}

func TestStageProgress(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	for _, name := range []string{"a.pdf", "b.pdf"} {
		check(t, os.WriteFile(filepath.Join(in, name), makePDF(name), 0600))
	}
	var log bytes.Buffer
	args := []string{"-input", in, "-output", out, "-lang", "en", "-progress"}
	check(t, run(args, &log))
	check(t, run(append(args, "-audit"), &log))
	for _, stage := range []string{"Files checked", "Covers and indexes", "PDF pages", "Book pages", "Building directories", "Publishing catalog", "Checking originals", "Checking catalog", "1 remaining", "0 remaining"} {
		if !strings.Contains(log.String(), stage) {
			t.Errorf("missing %q in %s", stage, log.String())
		}
	}
}
