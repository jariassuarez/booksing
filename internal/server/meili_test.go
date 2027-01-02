package server

import (
	"crypto/rand"
	"os"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

// Only point this test at a disposable server. It creates a new, unique index.
func TestMeiliImport(t *testing.T) {
	address := os.Getenv("BOOKSING_TEST_MEILI")
	if address == "" {
		t.Skip("set BOOKSING_TEST_MEILI to a disposable server")
	}
	index := "booksing-test-" + rand.Text()
	connect := func() *meiliDB {
		db, err := NewMeiliSearch(address, os.Getenv("BOOKSING_TEST_KEY"), index)
		testutil.Check(t, err)
		return db
	}
	db := connect()
	base := t.TempDir()
	im := serverImporter(t, base, db)
	testutil.Check(t, im.LoadState(db.index.CreatedAt))
	testutil.Check(t, im.Inbox.WriteFile("Órbita de la Luna.pdf", testutil.MakePDF("Lunar Odyssey"), 0600))
	testutil.Check(t, im.Inbox.WriteFile("test.cbz", testutil.MakeZIP(t, testutil.ComicEntries(t)), 0600))
	if s := im.Refresh(); s != (importer.Stats{Indexed: 2}) {
		t.Fatal(s)
	}
	result, err := db.GetBooks("Lunar", 9, 0)
	testutil.Check(t, err)
	if len(result.Items) != 1 || result.Items[0].Title != "Lunar Odyssey" {
		t.Fatal(result)
	}
	b, err := db.GetBook(result.Items[0].Hash)
	testutil.Check(t, err)
	if b.Pages != 1 || b.Format != "pdf" || b.OriginalName != "Órbita de la Luna.pdf" {
		t.Fatal(b)
	}

	db = connect()
	im = serverImporter(t, base, db)
	testutil.Check(t, im.LoadState(db.index.CreatedAt))
	testutil.Check(t, im.Inbox.WriteFile("test.cbr", testutil.MakeRAR(testutil.ComicEntries(t)), 0600))
	if s := im.Refresh(); s != (importer.Stats{Indexed: 1, Skipped: 2}) {
		t.Fatal(s)
	}
	count, err := db.GetBookCount()
	testutil.Check(t, err)
	if count != 3 {
		t.Fatal(count)
	}
	if err := db.AddBooks([]importer.Book{{Hash: "bad id"}}); err == nil {
		t.Fatal("failed indexing task reported success")
	}
}
