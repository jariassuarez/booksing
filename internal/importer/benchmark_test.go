package importer

import (
	"os"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

func fixtureLibrary(t testing.TB, db Writer) *Scanner {
	t.Helper()
	im := testImporter(t, t.TempDir(), db)
	testutil.CopyCorpus(t, im.Inbox)
	return im
}

func checkCorpus(t testing.TB, s Stats) {
	t.Helper()
	if s != (Stats{Indexed: 145, Duplicates: 7, Rejected: 1}) {
		t.Fatalf("unexpected corpus outcome %+v", s)
	}
}

func TestCorpus(t *testing.T) {
	db := new(memoryIndex)
	im := fixtureLibrary(t, db)
	checkCorpus(t, im.Refresh())
	if db.calls != 1 || len(db.added) != 145 {
		t.Fatal(db.calls, len(db.added))
	}
	hashes := make(map[string]bool)
	for _, b := range db.added {
		if hashes[b.Hash] || b.Hash == "" || b.Title == "" {
			t.Fatal(b)
		}
		hashes[b.Hash] = true
		if _, err := os.Stat(b.Path); err != nil {
			t.Fatal(err)
		}
		if b.HasCover {
			if _, err := os.Stat(b.CoverPath); err != nil {
				t.Fatal(err)
			}
		}
	}
	if s := im.Refresh(); s != (Stats{Skipped: 153}) || db.calls != 1 {
		t.Fatal(s)
	}
}

func BenchmarkImport(b *testing.B) {
	testutil.QuietBenchmark(b)
	b.Run("Cold", func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			db := new(memoryIndex)
			im := fixtureLibrary(b, db)
			b.StartTimer()
			s := im.Refresh()
			b.StopTimer()
			checkCorpus(b, s)
			if db.calls != 1 || len(db.added) != 145 {
				b.Fatal(db.calls, len(db.added))
			}
			b.StartTimer()
		}
	})
	b.Run("Unchanged", func(b *testing.B) {
		db := new(memoryIndex)
		im := fixtureLibrary(b, db)
		checkCorpus(b, im.Refresh())
		for b.Loop() {
			if s := im.Refresh(); s != (Stats{Skipped: 153}) || db.calls != 1 {
				b.Fatal(s)
			}
		}
	})
}
