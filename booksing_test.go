package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
	"time"
	"unicode/utf8"
)

type memoryIndex struct {
	added []Book
	calls int
	fail  bool
}

func (m *memoryIndex) AddBooks(b []Book) error {
	m.calls++
	if m.fail {
		return errors.New("batch failed")
	}
	m.added = append(m.added, b...)
	return nil
}

func (m *memoryIndex) GetBookCount() (int64, error) {
	if m.fail {
		return 0, errors.New("count unavailable")
	}
	return int64(len(m.added)), nil
}

func (m *memoryIndex) GetBook(hash string) (*Book, error) {
	for _, b := range m.added {
		if b.Hash == hash {
			return &b, nil
		}
	}
	return nil, ErrNotFound
}

func (m *memoryIndex) GetBooks(q string, limit, offset int64) (*SearchResult, error) {
	if m.fail {
		return nil, errors.New("search unavailable")
	}
	return &SearchResult{Items: append([]Book(nil), m.added...), Total: int64(len(m.added))}, nil
}

var generation = time.Unix(1600000000, 0)

func testImporter(t testing.TB, base string, writer bookWriter) *importer {
	t.Helper()
	cfg := configuration{
		BookDir: filepath.Join(base, "library"), ImportDir: filepath.Join(base, "inbox"),
		FailDir: filepath.Join(base, "failed"), Workers: 4, Timezone: "UTC",
	}
	check(t, cfg.prepareDirs())
	root := func(name string) *os.Root {
		r, err := os.OpenRoot(name)
		check(t, err)
		t.Cleanup(func() { r.Close() })
		return r
	}
	im := &importer{inbox: root(cfg.ImportDir), library: root(cfg.BookDir), failed: root(cfg.FailDir),
		cfg: cfg, writer: writer, zone: time.UTC, wake: make(chan struct{}, 1)}
	check(t, im.loadState(generation))
	return im
}

func TestRestartAddsOnlyNewBook(t *testing.T) {
	base := t.TempDir()
	db := new(memoryIndex)
	im := testImporter(t, base, db)
	original := readFile(t, "testdata/import/gutenberg/pg11.epub")
	check(t, im.inbox.Mkdir("nested", 0755))
	check(t, im.inbox.WriteFile("nested/alice.EPUB", original, 0444))
	if s := im.refresh(); s.Indexed != 1 || s.Errors != 0 {
		t.Fatal(s)
	}
	if got := db.added[0]; got.Author != "Lewis Carroll" || got.Format != "epub" || !bytes.Equal(readFile(t, got.Path), original) {
		t.Fatalf("wrong book %+v", got)
	}
	check(t, im.inbox.WriteFile("new.pdf", makePDF("New Arrival"), 0600))
	restarted := testImporter(t, base, db)
	if s := restarted.refresh(); s != (scanStats{Indexed: 1, Skipped: 1}) || db.calls != 2 || len(db.added) != 2 {
		t.Fatalf("restart %+v, calls=%d, documents=%d", s, db.calls, len(db.added))
	}
	if b := db.added[1]; b.Title != "New Arrival" || b.Author != "Sam Example" || b.Pages != 1 || b.Language != "en" {
		t.Fatal(b)
	}
	if s := restarted.refresh(); s != (scanStats{Skipped: 2}) || db.calls != 2 {
		t.Fatal(s)
	}
	if data := readFile(t, filepath.Join(im.cfg.ImportDir, "nested/alice.EPUB")); !bytes.Equal(data, original) {
		t.Fatal("original changed")
	}
	check(t, restarted.loadState(generation.Add(time.Hour)))
	if s := restarted.refresh(); s.Indexed != 2 || s.Errors != 0 {
		t.Fatal(s)
	}
}

func TestRetriesOnlyFailedWork(t *testing.T) {
	base := t.TempDir()
	db := &memoryIndex{fail: true}
	im := testImporter(t, base, db)
	for i := 0; i < 10; i++ {
		check(t, im.inbox.WriteFile(fmt.Sprintf("%d.pdf", i), makePDF("One"), 0600))
	}
	if s := im.refresh(); s.Errors != 1 || s.Duplicates != 9 || s.Indexed != 0 || len(im.state.Files) != 0 {
		t.Fatal(s)
	}
	db.fail = false
	im = testImporter(t, base, db)
	if s := im.refresh(); s.Errors != 0 || s.Indexed != 1 || s.Duplicates != 9 {
		t.Fatal(s)
	}
	if s := im.refresh(); s.Skipped != 10 {
		t.Fatal(s)
	}
	check(t, im.inbox.WriteFile("1.pdf", makePDF("Updated"), 0600))
	if s := im.refresh(); s.Indexed != 1 || s.Skipped != 9 {
		t.Fatal(s)
	}
	if !bytes.Equal(readFile(t, db.added[0].Path), makePDF("One")) {
		t.Fatal("older edition changed")
	}
}

func TestPoliciesAndInvalidFilesPreserveOriginals(t *testing.T) {
	base := t.TempDir()
	db := new(memoryIndex)
	im := testImporter(t, base, db)
	im.cfg.MaxSize = 4096
	im.cfg.AcceptedLanguages = []string{"nl"}
	check(t, im.loadState(generation))
	files := map[string][]byte{
		"big.epub": make([]byte, 4097), "english.pdf": makePDF("Test"), "bad.cbr": []byte("bad"),
		"bad.epub": []byte("bad"), "bad.cbz": []byte("bad"), "bad.pdf": []byte("bad"), "ignore.txt": []byte("test"),
	}
	for name, data := range files {
		check(t, im.inbox.WriteFile(name, data, 0600))
	}
	check(t, im.inbox.Symlink("english.pdf", "alias.pdf"))
	if s := im.refresh(); s != (scanStats{Rejected: 6}) || db.calls != 0 {
		t.Fatal(s)
	}
	for name, want := range files {
		if got := readFile(t, filepath.Join(im.cfg.ImportDir, name)); !bytes.Equal(got, want) {
			t.Fatal(name)
		}
	}
	failed, err := os.ReadDir(im.cfg.FailDir)
	check(t, err)
	if len(failed) != 4 {
		t.Fatal(failed)
	}
	if s := testImporter(t, base, db).refresh(); s.Indexed != 1 || s.Rejected != 5 {
		t.Fatal(s)
	}
}

func TestDestinationConflictNeverOverwrites(t *testing.T) {
	db := new(memoryIndex)
	im := testImporter(t, t.TempDir(), db)
	data := makePDF("Same Title")
	check(t, im.inbox.WriteFile("new.pdf", data, 0600))
	target := fmt.Sprintf("%s-%x.pdf", GetBookPath("Same Title", "Sam Example"), sha256.Sum256(data))
	check(t, im.library.MkdirAll(filepath.Dir(target), 0755))
	check(t, im.library.WriteFile(target, []byte("already here"), 0600))
	if s := im.refresh(); s.Errors != 1 || db.calls != 0 {
		t.Fatal(s)
	}
	if got := readFile(t, filepath.Join(im.cfg.BookDir, target)); string(got) != "already here" {
		t.Fatal("target changed")
	}
	if got := readFile(t, filepath.Join(im.cfg.ImportDir, "new.pdf")); !bytes.Equal(got, data) {
		t.Fatal("original changed")
	}
}

func TestStorageFailureCleansTemporaryFile(t *testing.T) {
	im := testImporter(t, t.TempDir(), new(memoryIndex))
	err := store(im.library, "broken.pdf", io.MultiReader(bytes.NewReader([]byte("partial")), iotest.ErrReader(io.ErrUnexpectedEOF)), 20)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(im.cfg.BookDir)
	check(t, err)
	if len(entries) != 0 {
		t.Fatal(entries)
	}
}

func TestRejectOverlappingRoots(t *testing.T) {
	base := t.TempDir()
	check(t, os.Symlink(base, filepath.Join(base, "alias")))
	for _, inbox := range []string{"books", "books/incoming", "alias/books"} {
		c := configuration{BookDir: filepath.Join(base, "books"), ImportDir: filepath.Join(base, inbox), FailDir: filepath.Join(base, "failed")}
		if c.prepareDirs() == nil {
			t.Fatalf("accepted %q", inbox)
		}
	}
}

func TestBatchFlushAfterRejection(t *testing.T) {
	db := new(memoryIndex)
	im := testImporter(t, t.TempDir(), db)
	results := make(chan outcome, batchSize+2)
	for i := range batchSize + 1 {
		id := fmt.Sprint(i)
		results <- outcome{source: source{path: id}, book: Book{Hash: id}, record: receipt{Hash: id}}
	}
	results <- outcome{source: source{path: "bad"}}
	close(results)
	if s := im.index(results); s.Indexed != batchSize+1 || s.Rejected != 1 || db.calls != 2 {
		t.Fatal(s)
	}
}

func TestUnicodeBookPath(t *testing.T) {
	want := filepath.Join("Á", "José_Álvarez", "José_Álvarez-Canción_del_pingüino")
	for _, author := range []string{"José Álvarez", "Jose\u0301 A\u0301lvarez"} {
		if got := GetBookPath("Canción del pingüino", author); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	long := strings.Repeat("ñ", 38)
	short := strings.Repeat("ñ", 37)
	if path := GetBookPath(long, long); !utf8.ValidString(path) || path != filepath.Join("ñ", short, short+"-"+short) {
		t.Errorf("invalid truncated path %q", path)
	}
	if path := GetBookPath("../Niño: ¿qué?", "A/..\\Ñ"); path != filepath.Join("A", "AÑ", "AÑ-Niño_qué") {
		t.Errorf("unsafe path %q", path)
	}
}

func TestOneCopyForIdenticalUntitledFiles(t *testing.T) {
	base := t.TempDir()
	db := new(memoryIndex)
	im := testImporter(t, base, db)
	data := makePDF("")
	check(t, im.inbox.WriteFile("Árbol Ñandú.pdf", data, 0600))
	if s := im.refresh(); s.Indexed != 1 {
		t.Fatal(s)
	}
	path := im.state.Files["Árbol Ñandú.pdf"].Path
	if !strings.Contains(filepath.Base(path), "Árbol_Ñandú") || !bytes.Equal(readFile(t, db.added[0].Path), data) {
		t.Fatal("missing original title or incorrect copy", path)
	}
	im = testImporter(t, base, db)
	check(t, im.inbox.WriteFile("Different Name.pdf", data, 0600))
	if s := im.refresh(); s != (scanStats{Skipped: 1, Duplicates: 1}) || db.calls != 1 {
		t.Fatal(s)
	}
	if path != im.state.Files["Different Name.pdf"].Path {
		t.Fatal("duplicate library files")
	}
}

func TestConcurrentUntitledCopies(t *testing.T) {
	db := new(memoryIndex)
	im := testImporter(t, t.TempDir(), db)
	data := makeZIP(t, []testEntry{{"page.png", pageImage(t, 3)}})
	for _, name := range []string{"Café.cbz", "Niñez.cbz", "Árbol.cbz"} {
		check(t, im.inbox.WriteFile(name, data, 0600))
	}
	if s := im.refresh(); s != (scanStats{Indexed: 1, Duplicates: 2}) {
		t.Fatal(s)
	}
	book := db.added[0]
	for _, rec := range im.state.Files {
		if filepath.Join(im.cfg.BookDir, rec.Path) != book.Path || filepath.Join(im.cfg.BookDir, rec.Cover) != book.CoverPath {
			t.Fatal("duplicate book or cover", rec)
		}
	}
}

func TestSameTitleDifferentEditions(t *testing.T) {
	db := new(memoryIndex)
	im := testImporter(t, t.TempDir(), db)
	first, second := makePDF("Twin"), makePDF("Twin")
	second = bytes.Replace(second, []byte("short"), []byte("great"), 1)
	check(t, im.inbox.WriteFile("a.pdf", first, 0600))
	check(t, im.inbox.WriteFile("b.pdf", second, 0600))
	if s := im.refresh(); s.Indexed != 2 || s.Errors != 0 {
		t.Fatal(s)
	}
	if db.added[0].Hash == db.added[1].Hash || db.added[0].Path == db.added[1].Path {
		t.Fatal("edition collision")
	}
}

func TestCheckpointProtection(t *testing.T) {
	im := testImporter(t, t.TempDir(), new(memoryIndex))
	check(t, im.library.WriteFile(checkpoint, []byte("mine"), 0600))
	if err := im.loadState(generation); err == nil {
		t.Fatal("expected invalid checkpoint to stop import")
	}
	if string(readFile(t, filepath.Join(im.cfg.BookDir, checkpoint))) != "mine" {
		t.Fatal("checkpoint overwritten")
	}
}

func TestExistingPDFCheckpoint(t *testing.T) {
	base := t.TempDir()
	db := new(memoryIndex)
	im := testImporter(t, base, db)
	check(t, im.inbox.WriteFile("a.pdf", makePDF("Cover"), 0444))
	if s := im.refresh(); s.Indexed != 1 {
		t.Fatal(s)
	}
	rec := im.state.Files["a.pdf"]
	check(t, im.library.Remove(rec.Cover))
	rec.Cover = ""
	im.state.Files["a.pdf"] = rec
	check(t, im.saveState())
	im = testImporter(t, base, db)
	if s := im.refresh(); s.Indexed != 1 || db.calls != 2 || !db.added[1].HasCover {
		t.Fatal("expected the server to update the existing document", s)
	}
	checkPDFCover(t, readFile(t, db.added[1].CoverPath))
	if s := im.refresh(); s.Skipped != 1 {
		t.Fatal(s)
	}
	rec.Reason = "PDF cover unavailable"
	if !im.present(rec) {
		t.Fatal("an unavailable preview would trigger endless reprocessing")
	}
}
