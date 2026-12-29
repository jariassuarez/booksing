package main

import (
	"crypto/rand"
	"os"
	"testing"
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
		check(t, err)
		return db
	}
	db := connect()
	base := t.TempDir()
	im := testImporter(t, base, db)
	check(t, im.loadState(db.index.CreatedAt))
	check(t, im.inbox.WriteFile("Órbita de la Luna.pdf", makePDF("Lunar Odyssey"), 0600))
	check(t, im.inbox.WriteFile("test.cbz", makeZIP(t, comicEntries(t)), 0600))
	if s := im.refresh(); s != (scanStats{Indexed: 2}) {
		t.Fatal(s)
	}
	result, err := db.GetBooks("Lunar", 9, 0)
	check(t, err)
	if len(result.Items) != 1 || result.Items[0].Title != "Lunar Odyssey" {
		t.Fatal(result)
	}
	b, err := db.GetBook(result.Items[0].Hash)
	check(t, err)
	if b.Pages != 1 || b.Format != "pdf" || b.OriginalName != "Órbita de la Luna.pdf" {
		t.Fatal(b)
	}

	db = connect()
	im = testImporter(t, base, db)
	check(t, im.loadState(db.index.CreatedAt))
	check(t, im.inbox.WriteFile("test.cbr", makeRAR(comicEntries(t)), 0600))
	if s := im.refresh(); s != (scanStats{Indexed: 1, Skipped: 2}) {
		t.Fatal(s)
	}
	count, err := db.GetBookCount()
	check(t, err)
	if count != 3 {
		t.Fatal(count)
	}
	if err := db.AddBooks([]Book{{Hash: "bad id"}}); err == nil {
		t.Fatal("failed indexing task reported success")
	}
}
