package catalog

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

	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

func testSearchBook(t *testing.T, paragraph string) []byte {
	t.Helper()
	return testutil.MakeZIP(t, []testutil.Entry{
		{Name: "META-INF/container.xml", Data: []byte(`<container><rootfiles><rootfile full-path="package.opf"/></rootfiles></container>`)},
		{Name: "package.opf", Data: []byte(`<package><metadata><title>Seasons</title><creator>A Person</creator><language>en</language></metadata><manifest><item id="c" href="chapter.xhtml"/><item id="img" properties="cover-image" href="cover.png"/></manifest><spine><itemref idref="c"/></spine></package>`)},
		{Name: "cover.png", Data: testutil.PageImage(t, 1)},
		{Name: "chapter.xhtml", Data: []byte("<html><body><p>" + paragraph + "</p></body></html>")},
	})
}

func TestRepairSettingsAndDetailUpgrade(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	testutil.Check(t, os.Mkdir(filepath.Join(in, "Hidden"), 0700))
	for _, name := range []string{"one.epub", "Hidden/two.epub"} {
		testutil.Check(t, os.WriteFile(filepath.Join(in, name), testSearchBook(t, name), 0600))
	}
	args := []string{"-input", in, "-output", out}
	testutil.Check(t, RunCLI(append(args, "-epub-text", "-comic-pages", "-lang", "en", "-exclude", "Hidden", "-languages", "en,fr", "-max-size", "10000000"), io.Discard))
	first := readCatalog(t, out)
	key := first.Files["one.epub"].Hash
	item := first.Books[key]
	if item.EPUB == nil || item.SearchFilter == "" || len(first.Files) != 1 {
		t.Fatal("missing initial index or incorrect scope")
	}
	testutil.Check(t, os.Remove(filepath.Join(out, "index.html")))
	testutil.Check(t, RunCLI(append(args, "-repair"), io.Discard))
	repaired := readCatalog(t, out)
	if len(repaired.Files) != 1 || repaired.Policy != first.Policy || repaired.Language != "en" || !repaired.EPUBSearch || len(repaired.Settings.Excluded) != 1 {
		t.Fatal("repair changed the catalog settings")
	}
	testutil.Check(t, RunCLI(append(args, "-audit"), io.Discard))
	// Simulate an existing, owned detail page with an older toolbar.
	page := filepath.Join(out, item.Detail.Path)
	previous := bytes.Replace(testutil.ReadFile(t, page), []byte("Edit and view copies"), []byte("Earlier toolbar"), 1)
	testutil.Check(t, os.WriteFile(page, previous, 0600))
	item.SearchFilter = ""
	item.Detail.Digest = fmt.Sprintf("%x", sha256.Sum256(previous))
	repaired.Books[key] = item
	repaired.PageSignature = ""
	repaired.Settings = nil
	raw, err := json.Marshal(repaired)
	testutil.Check(t, err)
	testutil.Check(t, os.WriteFile(filepath.Join(out, catalogManifest), raw, 0600))
	testutil.Check(t, RunCLI(append(args, "-repair"), io.Discard))
	migrated := readCatalog(t, out)
	if migrated.Books[key].SearchFilter == "" || migrated.Policy != first.Policy || len(migrated.Files) != 1 || !bytes.Contains(testutil.ReadFile(t, page), []byte("Edit and view copies")) {
		t.Fatal("legacy settings or detail migration failed")
	}
	testutil.Check(t, RunCLI(append(args, "-audit"), io.Discard))
}

func TestCoverAndPresentationCache(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	testutil.Check(t, os.WriteFile(filepath.Join(in, "one.epub"), testSearchBook(t, "Summer"), 0600))
	testutil.Check(t, os.WriteFile(filepath.Join(in, "second.cbz"), testutil.MakeZIP(t, testutil.ComicEntries(t)), 0600))
	opt := Options{Input: in, Output: out, Lang: "en"}
	testutil.Check(t, Generate(opt, io.Discard))
	first := readCatalog(t, out)
	key := first.Files["one.epub"].Hash
	cover := first.Books[key].CoverDigest
	if cover == "" {
		t.Fatal("missing embedded cover")
	}
	edit := filepath.Join(t.TempDir(), "edit.json")
	raw, err := json.Marshal(editFile{Version: 1, Books: map[string]editPatch{key: {bookEdit: bookEdit{Cover: testutil.PageImage(t, 99)}}}})
	testutil.Check(t, err)
	testutil.Check(t, os.WriteFile(edit, raw, 0600))
	opt.Apply = edit
	testutil.Check(t, Generate(opt, io.Discard))
	opt.Apply = ""
	opt.EPUBText = true
	testutil.Check(t, Generate(opt, io.Discard))
	item := readCatalog(t, out).Books[key]
	if item.Base == nil || item.Base.CoverDigest != cover || item.CoverDigest == cover {
		t.Fatal("cover digest mixup")
	}
	index := filepath.Join(out, item.EPUB.Text.Path)
	before, err := os.Stat(index)
	testutil.Check(t, err)
	opt.Lang = "es"
	opt.ComicPages = true
	var log bytes.Buffer
	testutil.Check(t, Generate(opt, &log))
	after, err := os.Stat(index)
	testutil.Check(t, err)
	state := readCatalog(t, out)
	if !os.SameFile(before, after) || !strings.Contains(log.String(), "2 reused") || len(state.Books[first.Files["second.cbz"].Hash].Images) != 3 {
		t.Fatal(log.String())
	}
	opt.Audit = true
	testutil.Check(t, Generate(opt, io.Discard))
}

func TestTrashAndCleanup(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	opt := Options{Input: in, Output: out, Lang: "en", EPUBText: true}
	testutil.Check(t, os.Mkdir(filepath.Join(in, "Novels"), 0700))
	name := filepath.Join("Novels", "año.epub")
	path := filepath.Join(in, name)
	data := testSearchBook(t, "A summer day")
	testutil.Check(t, os.WriteFile(path, data, 0600))
	testutil.Check(t, Generate(opt, io.Discard))
	state := readCatalog(t, out)
	hash := state.Files[name].Hash
	action := FileAction{Name: name, Hash: hash, Action: "trash"}
	testutil.Check(t, action.Perform(in, out, "en", nil))
	trash := MaintenancePlan{Dir: in}
	clean := MaintenancePlan{Dir: out, Cleanup: true}
	ctx := context.Background()
	testutil.Check(t, trash.Preview(ctx))
	if len(trash.Files) != 1 || trash.Files[0].Original != name || trash.Files[0].Info.Size() != int64(len(data)) {
		t.Fatal(trash.Files)
	}
	testutil.Check(t, os.WriteFile(path, []byte("unrelated"), 0600))
	if trash.Restore(0) == nil || string(testutil.ReadFile(t, path)) != "unrelated" {
		t.Fatal("restore overwrote new file")
	}
	testutil.Check(t, os.Remove(path))
	testutil.Check(t, clean.Preview(ctx))
	if len(clean.Files) < 3 {
		t.Fatal(clean.Files)
	}
	testutil.Check(t, trash.Restore(0))
	if !bytes.Equal(data, testutil.ReadFile(t, path)) {
		t.Fatal("restore changed file")
	}
	testutil.Check(t, Generate(opt, io.Discard))
	if clean.Clean() == nil {
		t.Fatal("stale plan was accepted")
	}
	testutil.Check(t, clean.Preview(ctx))
	if len(clean.Files) != 0 {
		t.Fatal("active outputs listed for cleanup")
	}
	testutil.Check(t, action.Perform(in, out, "en", nil))
	testutil.Check(t, clean.Preview(ctx))
	owned := state.Books[hash]
	detail := filepath.Join(out, owned.Detail.Path)
	sentinel := filepath.Join(out, "covers", strings.Repeat("a", 64)+".jpg")
	testutil.Check(t, os.WriteFile(detail, []byte("my edit"), 0600))
	testutil.Check(t, os.WriteFile(sentinel, []byte("untracked"), 0600))
	if clean.Clean() == nil {
		t.Fatal("changed output was removed")
	}
	testutil.Check(t, clean.Preview(ctx))
	testutil.Check(t, clean.Clean())
	if string(testutil.ReadFile(t, detail)) != "my edit" || string(testutil.ReadFile(t, sentinel)) != "untracked" {
		t.Fatal("unrelated file modified")
	}
	if _, err := os.Stat(filepath.Join(out, owned.EPUB.Text.Path)); !os.IsNotExist(err) {
		t.Fatal("retired index retained")
	}
	testutil.Check(t, trash.Preview(ctx))
	if len(trash.Files) != 1 || !bytes.Equal(testutil.ReadFile(t, filepath.Join(in, trash.Files[0].Path)), data) {
		t.Fatal("cleanup altered the trash")
	}
	opt.Audit = true
	testutil.Check(t, Generate(opt, io.Discard))
}

func TestStageProgress(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	for _, name := range []string{"a.pdf", "b.pdf"} {
		testutil.Check(t, os.WriteFile(filepath.Join(in, name), testutil.MakePDF(name), 0600))
	}
	var log bytes.Buffer
	args := []string{"-input", in, "-output", out, "-lang", "en", "-progress"}
	testutil.Check(t, RunCLI(args, &log))
	testutil.Check(t, RunCLI(append(args, "-audit"), &log))
	for _, stage := range []string{"Files checked", "Covers and indexes", "PDF pages", "Book pages", "Building directories", "Publishing catalog", "Checking originals", "Checking catalog", "1 remaining", "0 remaining"} {
		if !strings.Contains(log.String(), stage) {
			t.Errorf("missing %q in %s", stage, log.String())
		}
	}
}
