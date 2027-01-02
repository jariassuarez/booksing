package importer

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

	"github.com/jariassuarez/booksing/v12/internal/storage"
	"github.com/jariassuarez/booksing/v12/internal/testutil"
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

var generation = time.Unix(1600000000, 0)

func testImporter(t testing.TB, base string, writer Writer) *Scanner {
	t.Helper()
	cfg := Config{
		BookDir: filepath.Join(base, "library"), ImportDir: filepath.Join(base, "inbox"),
		FailDir: filepath.Join(base, "failed"), Workers: 4, Timezone: "UTC",
	}
	testutil.Check(t, cfg.PrepareDirs())
	root := func(name string) *os.Root {
		r, err := os.OpenRoot(name)
		testutil.Check(t, err)
		t.Cleanup(func() { r.Close() })
		return r
	}
	im := &Scanner{Inbox: root(cfg.ImportDir), Library: root(cfg.BookDir), Failed: root(cfg.FailDir),
		Config: cfg, Writer: writer, Zone: time.UTC, Wake: make(chan struct{}, 1)}
	testutil.Check(t, im.LoadState(generation))
	return im
}

func TestRestartAddsOnlyNewBook(t *testing.T) {
	base := t.TempDir()
	db := new(memoryIndex)
	im := testImporter(t, base, db)
	original := testutil.ReadFile(t, "../../testdata/import/gutenberg/pg11.epub")
	testutil.Check(t, im.Inbox.Mkdir("nested", 0755))
	testutil.Check(t, im.Inbox.WriteFile("nested/alice.EPUB", original, 0444))
	if s := im.Refresh(); s.Indexed != 1 || s.Errors != 0 {
		t.Fatal(s)
	}
	if got := db.added[0]; got.Author != "Lewis Carroll" || got.Format != "epub" || !bytes.Equal(testutil.ReadFile(t, got.Path), original) {
		t.Fatalf("wrong book %+v", got)
	}
	testutil.Check(t, im.Inbox.WriteFile("new.pdf", testutil.MakePDF("New Arrival"), 0600))
	restarted := testImporter(t, base, db)
	if s := restarted.Refresh(); s != (Stats{Indexed: 1, Skipped: 1}) || db.calls != 2 || len(db.added) != 2 {
		t.Fatalf("restart %+v, calls=%d, documents=%d", s, db.calls, len(db.added))
	}
	if b := db.added[1]; b.Title != "New Arrival" || b.Author != "Sam Example" || b.Pages != 1 || b.Language != "en" {
		t.Fatal(b)
	}
	if s := restarted.Refresh(); s != (Stats{Skipped: 2}) || db.calls != 2 {
		t.Fatal(s)
	}
	if data := testutil.ReadFile(t, filepath.Join(im.Config.ImportDir, "nested/alice.EPUB")); !bytes.Equal(data, original) {
		t.Fatal("original changed")
	}
	testutil.Check(t, restarted.LoadState(generation.Add(time.Hour)))
	if s := restarted.Refresh(); s.Indexed != 2 || s.Errors != 0 {
		t.Fatal(s)
	}
}

func TestRetriesOnlyFailedWork(t *testing.T) {
	base := t.TempDir()
	db := &memoryIndex{fail: true}
	im := testImporter(t, base, db)
	for i := 0; i < 10; i++ {
		testutil.Check(t, im.Inbox.WriteFile(fmt.Sprintf("%d.pdf", i), testutil.MakePDF("One"), 0600))
	}
	if s := im.Refresh(); s.Errors != 1 || s.Duplicates != 9 || s.Indexed != 0 || len(im.state.Files) != 0 {
		t.Fatal(s)
	}
	db.fail = false
	im = testImporter(t, base, db)
	if s := im.Refresh(); s.Errors != 0 || s.Indexed != 1 || s.Duplicates != 9 {
		t.Fatal(s)
	}
	if s := im.Refresh(); s.Skipped != 10 {
		t.Fatal(s)
	}
	testutil.Check(t, im.Inbox.WriteFile("1.pdf", testutil.MakePDF("Updated"), 0600))
	if s := im.Refresh(); s.Indexed != 1 || s.Skipped != 9 {
		t.Fatal(s)
	}
	if !bytes.Equal(testutil.ReadFile(t, db.added[0].Path), testutil.MakePDF("One")) {
		t.Fatal("older edition changed")
	}
}

func TestPoliciesAndInvalidFilesPreserveOriginals(t *testing.T) {
	base := t.TempDir()
	db := new(memoryIndex)
	im := testImporter(t, base, db)
	im.Config.MaxSize = 4096
	im.Config.AcceptedLanguages = []string{"nl"}
	testutil.Check(t, im.LoadState(generation))
	files := map[string][]byte{
		"big.epub": make([]byte, 4097), "english.pdf": testutil.MakePDF("Test"), "bad.cbr": []byte("bad"),
		"bad.epub": []byte("bad"), "bad.cbz": []byte("bad"), "bad.pdf": []byte("bad"), "ignore.txt": []byte("test"),
	}
	for name, data := range files {
		testutil.Check(t, im.Inbox.WriteFile(name, data, 0600))
	}
	testutil.Check(t, im.Inbox.Symlink("english.pdf", "alias.pdf"))
	if s := im.Refresh(); s != (Stats{Rejected: 6}) || db.calls != 0 {
		t.Fatal(s)
	}
	for name, want := range files {
		if got := testutil.ReadFile(t, filepath.Join(im.Config.ImportDir, name)); !bytes.Equal(got, want) {
			t.Fatal(name)
		}
	}
	failed, err := os.ReadDir(im.Config.FailDir)
	testutil.Check(t, err)
	if len(failed) != 4 {
		t.Fatal(failed)
	}
	if s := testImporter(t, base, db).Refresh(); s.Indexed != 1 || s.Rejected != 5 {
		t.Fatal(s)
	}
}

func TestDestinationConflictNeverOverwrites(t *testing.T) {
	db := new(memoryIndex)
	im := testImporter(t, t.TempDir(), db)
	data := testutil.MakePDF("Same Title")
	testutil.Check(t, im.Inbox.WriteFile("new.pdf", data, 0600))
	target := fmt.Sprintf("%s-%x.pdf", GetBookPath("Same Title", "Sam Example"), sha256.Sum256(data))
	testutil.Check(t, im.Library.MkdirAll(filepath.Dir(target), 0755))
	testutil.Check(t, im.Library.WriteFile(target, []byte("already here"), 0600))
	if s := im.Refresh(); s.Errors != 1 || db.calls != 0 {
		t.Fatal(s)
	}
	if got := testutil.ReadFile(t, filepath.Join(im.Config.BookDir, target)); string(got) != "already here" {
		t.Fatal("target changed")
	}
	if got := testutil.ReadFile(t, filepath.Join(im.Config.ImportDir, "new.pdf")); !bytes.Equal(got, data) {
		t.Fatal("original changed")
	}
}

func TestStorageFailureCleansTemporaryFile(t *testing.T) {
	im := testImporter(t, t.TempDir(), new(memoryIndex))
	err := storage.Store(im.Library, "broken.pdf", io.MultiReader(bytes.NewReader([]byte("partial")), iotest.ErrReader(io.ErrUnexpectedEOF)), 20)
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(im.Config.BookDir)
	testutil.Check(t, err)
	if len(entries) != 0 {
		t.Fatal(entries)
	}
}

func TestRejectOverlappingRoots(t *testing.T) {
	base := t.TempDir()
	testutil.Check(t, os.Symlink(base, filepath.Join(base, "alias")))
	for _, inbox := range []string{"books", "books/incoming", "alias/books"} {
		c := Config{BookDir: filepath.Join(base, "books"), ImportDir: filepath.Join(base, inbox), FailDir: filepath.Join(base, "failed")}
		if c.PrepareDirs() == nil {
			t.Fatalf("accepted %q", inbox)
		}
	}
}

func TestBatchFlushAfterRejection(t *testing.T) {
	db := new(memoryIndex)
	im := testImporter(t, t.TempDir(), db)
	results := make(chan Outcome, batchSize+2)
	for i := range batchSize + 1 {
		id := fmt.Sprint(i)
		results <- Outcome{Source: Source{Path: id}, Book: Book{Hash: id}, Record: Receipt{Hash: id}}
	}
	results <- Outcome{Source: Source{Path: "bad"}}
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
	data := testutil.MakePDF("")
	testutil.Check(t, im.Inbox.WriteFile("Árbol Ñandú.pdf", data, 0600))
	if s := im.Refresh(); s.Indexed != 1 {
		t.Fatal(s)
	}
	path := im.state.Files["Árbol Ñandú.pdf"].Path
	if !strings.Contains(filepath.Base(path), "Árbol_Ñandú") || !bytes.Equal(testutil.ReadFile(t, db.added[0].Path), data) {
		t.Fatal("missing original title or incorrect copy", path)
	}
	im = testImporter(t, base, db)
	testutil.Check(t, im.Inbox.WriteFile("Different Name.pdf", data, 0600))
	if s := im.Refresh(); s != (Stats{Skipped: 1, Duplicates: 1}) || db.calls != 1 {
		t.Fatal(s)
	}
	if path != im.state.Files["Different Name.pdf"].Path {
		t.Fatal("duplicate library files")
	}
}

func TestConcurrentUntitledCopies(t *testing.T) {
	db := new(memoryIndex)
	im := testImporter(t, t.TempDir(), db)
	data := testutil.MakeZIP(t, []testutil.Entry{{Name: "page.png", Data: testutil.PageImage(t, 3)}})
	for _, name := range []string{"Café.cbz", "Niñez.cbz", "Árbol.cbz"} {
		testutil.Check(t, im.Inbox.WriteFile(name, data, 0600))
	}
	if s := im.Refresh(); s != (Stats{Indexed: 1, Duplicates: 2}) {
		t.Fatal(s)
	}
	book := db.added[0]
	for _, rec := range im.state.Files {
		if filepath.Join(im.Config.BookDir, rec.Path) != book.Path || filepath.Join(im.Config.BookDir, rec.Cover) != book.CoverPath {
			t.Fatal("duplicate book or cover", rec)
		}
	}
}

func TestSameTitleDifferentEditions(t *testing.T) {
	db := new(memoryIndex)
	im := testImporter(t, t.TempDir(), db)
	first, second := testutil.MakePDF("Twin"), testutil.MakePDF("Twin")
	second = bytes.Replace(second, []byte("short"), []byte("great"), 1)
	testutil.Check(t, im.Inbox.WriteFile("a.pdf", first, 0600))
	testutil.Check(t, im.Inbox.WriteFile("b.pdf", second, 0600))
	if s := im.Refresh(); s.Indexed != 2 || s.Errors != 0 {
		t.Fatal(s)
	}
	if db.added[0].Hash == db.added[1].Hash || db.added[0].Path == db.added[1].Path {
		t.Fatal("edition collision")
	}
}

func TestCheckpointProtection(t *testing.T) {
	im := testImporter(t, t.TempDir(), new(memoryIndex))
	testutil.Check(t, im.Library.WriteFile(checkpoint, []byte("mine"), 0600))
	if err := im.LoadState(generation); err == nil {
		t.Fatal("expected invalid checkpoint to stop import")
	}
	if string(testutil.ReadFile(t, filepath.Join(im.Config.BookDir, checkpoint))) != "mine" {
		t.Fatal("checkpoint overwritten")
	}
}

func TestExistingPDFCheckpoint(t *testing.T) {
	base := t.TempDir()
	db := new(memoryIndex)
	im := testImporter(t, base, db)
	testutil.Check(t, im.Inbox.WriteFile("a.pdf", testutil.MakePDF("Cover"), 0444))
	if s := im.Refresh(); s.Indexed != 1 {
		t.Fatal(s)
	}
	rec := im.state.Files["a.pdf"]
	testutil.Check(t, im.Library.Remove(rec.Cover))
	rec.Cover = ""
	im.state.Files["a.pdf"] = rec
	testutil.Check(t, im.saveState())
	im = testImporter(t, base, db)
	if s := im.Refresh(); s.Indexed != 1 || db.calls != 2 || !db.added[1].HasCover {
		t.Fatal("expected the server to update the existing document", s)
	}
	testutil.CheckPDFCover(t, testutil.ReadFile(t, db.added[1].CoverPath))
	if s := im.Refresh(); s.Skipped != 1 {
		t.Fatal(s)
	}
	rec.Reason = "PDF cover unavailable"
	if !im.present(rec) {
		t.Fatal("an unavailable preview would trigger endless reprocessing")
	}
}
