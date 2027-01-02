package server

import (
	"crypto/rand"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

func meiliLibrary(t testing.TB, db importer.Writer) *importer.Scanner {
	t.Helper()
	im := serverImporter(t, t.TempDir(), db)
	testutil.CopyCorpus(t, im.Inbox)
	return im
}

func checkMeiliCorpus(t testing.TB, s importer.Stats) {
	t.Helper()
	if s != (importer.Stats{Indexed: 145, Duplicates: 7, Rejected: 1}) {
		t.Fatalf("unexpected corpus outcome %+v", s)
	}
}

// BenchmarkMeiliImport measures confirmed submissions on a disposable local
// server. Use -benchtime=1x. Each iteration creates its own index.
func BenchmarkMeiliImport(b *testing.B) {
	testutil.QuietBenchmark(b)
	address := os.Getenv("BOOKSING_TEST_MEILI")
	if address == "" {
		b.Skip("set BOOKSING_TEST_MEILI to a disposable local server")
	}
	u, err := url.Parse(address)
	testutil.Check(b, err)
	if u.Hostname() != "127.0.0.1" && u.Hostname() != "::1" {
		b.Fatal("fixture benchmarks require a loopback address")
	}
	for _, scenario := range []string{"Cold", "RestartPlusOne", "Unchanged"} {
		b.Run(scenario, func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				name := "booksing-bench-" + rand.Text()
				connect := func() *meiliDB {
					db, err := NewMeiliSearch(address, os.Getenv("BOOKSING_TEST_KEY"), name)
					testutil.Check(b, err)
					return db
				}
				db := connect()
				im := meiliLibrary(b, db)
				im.Config.MeiliAddress, im.Config.MeiliIndex = address, name
				testutil.Check(b, im.LoadState(db.index.CreatedAt))
				want := int64(145)
				if scenario != "Cold" {
					checkMeiliCorpus(b, im.Refresh())
				}
				if scenario == "RestartPlusOne" {
					testutil.Check(b, im.Inbox.WriteFile("next.pdf", testutil.MakePDF("Lunar Odyssey"), 0444))
					want++
				}
				b.StartTimer()
				if scenario == "RestartPlusOne" {
					db = connect()
					im.Writer = db
					testutil.Check(b, im.LoadState(db.index.CreatedAt))
				}
				s := im.Refresh()
				b.StopTimer()
				switch scenario {
				case "Cold":
					checkMeiliCorpus(b, s)
				case "RestartPlusOne":
					if s != (importer.Stats{Indexed: 1, Skipped: 153}) {
						b.Fatal(s)
					}
					testutil.CheckPDFCover(b, testutil.ReadFile(b, filepath.Join(im.Config.BookDir, im.Receipt("next.pdf").Cover)))
				case "Unchanged":
					if s != (importer.Stats{Skipped: 153}) {
						b.Fatal(s)
					}
				}
				count, err := db.GetBookCount()
				testutil.Check(b, err)
				if count != want {
					b.Fatalf("expected %d documents, got %d", want, count)
				}
				b.StartTimer()
			}
		})
	}
}
