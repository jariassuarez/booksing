package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Always import disposable copies. Restrict the input to the two fixture sets
// and fail the run if the workload or the expected output changes.
func fixtureLibrary(t testing.TB, db bookWriter) *importer {
	t.Helper()
	im := testImporter(t, t.TempDir(), db)
	total := 0
	for _, dir := range []string{"gutenberg", "odd-collection"} {
		check(t, im.inbox.Mkdir(dir, 0755))
		files, err := filepath.Glob(filepath.Join("testdata", "import", dir, "*.epub"))
		check(t, err)
		for _, path := range files {
			check(t, im.inbox.WriteFile(filepath.Join(dir, filepath.Base(path)), readFile(t, path), 0444))
			total++
		}
	}
	if total != 153 {
		t.Fatalf("expected 153 fixture inputs, found %d", total)
	}
	return im
}

func checkCorpus(t testing.TB, s scanStats) {
	t.Helper()
	if s != (scanStats{Indexed: 145, Duplicates: 7, Rejected: 1}) {
		t.Fatalf("unexpected corpus outcome %+v", s)
	}
}

func TestCorpus(t *testing.T) {
	db := new(memoryIndex)
	im := fixtureLibrary(t, db)
	checkCorpus(t, im.refresh())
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
	if s := im.refresh(); s != (scanStats{Skipped: 153}) || db.calls != 1 {
		t.Fatal(s)
	}
}

func quietBenchmark(b *testing.B) {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	b.Cleanup(func() { slog.SetDefault(previous) })
}

func BenchmarkImport(b *testing.B) {
	quietBenchmark(b)
	b.Run("Cold", func(b *testing.B) {
		for b.Loop() {
			b.StopTimer()
			db := new(memoryIndex)
			im := fixtureLibrary(b, db)
			b.StartTimer()
			s := im.refresh()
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
		checkCorpus(b, im.refresh())
		for b.Loop() {
			if s := im.refresh(); s != (scanStats{Skipped: 153}) || db.calls != 1 {
				b.Fatal(s)
			}
		}
	})
}

// BenchmarkMeiliImport measures confirmed submissions on a disposable local
// server. Use -benchtime=1x. Each iteration creates its own index.
func BenchmarkMeiliImport(b *testing.B) {
	quietBenchmark(b)
	address := os.Getenv("BOOKSING_TEST_MEILI")
	if address == "" {
		b.Skip("set BOOKSING_TEST_MEILI to a disposable local server")
	}
	u, err := url.Parse(address)
	check(b, err)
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
					check(b, err)
					return db
				}
				db := connect()
				im := fixtureLibrary(b, db)
				im.cfg.MeiliAddress, im.cfg.MeiliIndex = address, name
				check(b, im.loadState(db.index.CreatedAt))
				want := int64(145)
				if scenario != "Cold" {
					checkCorpus(b, im.refresh())
				}
				if scenario == "RestartPlusOne" {
					check(b, im.inbox.WriteFile("next.pdf", makePDF("Lunar Odyssey"), 0444))
					want++
				}
				b.StartTimer()
				if scenario == "RestartPlusOne" {
					db = connect()
					im.writer = db
					check(b, im.loadState(db.index.CreatedAt))
				}
				s := im.refresh()
				b.StopTimer()
				switch scenario {
				case "Cold":
					checkCorpus(b, s)
				case "RestartPlusOne":
					if s != (scanStats{Indexed: 1, Skipped: 153}) {
						b.Fatal(s)
					}
					checkPDFCover(b, readFile(b, filepath.Join(im.cfg.BookDir, im.state.Files["next.pdf"].Cover)))
				case "Unchanged":
					if s != (scanStats{Skipped: 153}) {
						b.Fatal(s)
					}
				}
				count, err := db.GetBookCount()
				check(b, err)
				if count != want {
					b.Fatalf("expected %d documents, got %d", want, count)
				}
				b.StartTimer()
			}
		})
	}
}

// BenchmarkCatalog times the default linked export. Input preparation,
// link checks, output inspection and the audit are outside the timed interval.
func BenchmarkCatalog(b *testing.B) {
	quietBenchmark(b)
	for _, scenario := range []string{"First", "Unchanged", "AddOne"} {
		b.Run(scenario, func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				im := fixtureLibrary(b, new(memoryIndex))
				opt := options{input: im.cfg.ImportDir, output: b.TempDir(), workers: 4}
				want := 145
				if scenario != "First" {
					check(b, generate(opt, io.Discard))
				}
				if scenario == "AddOne" {
					pdf := pdfStreams("Next", "0.9 0.2 0.05 rg 0 0 180 240 re f\n0 0 0 rg BT /F1 12 Tf 12 200 Td (Next book) Tj ET\n")
					check(b, im.inbox.WriteFile("next.pdf", pdf, 0444))
					want++
				}
				var log bytes.Buffer
				b.StartTimer()
				err := generate(opt, &log)
				b.StopTimer()
				check(b, err)
				var state catalogState
				check(b, json.Unmarshal(readFile(b, filepath.Join(opt.output, catalogManifest)), &state))
				var rejected, indexed int
				for name, rec := range state.Files {
					if rec.Failed != "" {
						rejected++
					}
					if rec.Hash != "" {
						indexed++
						if !slices.Contains(state.Books[rec.Hash].Folders, filepath.ToSlash(filepath.Dir(name))) {
							b.Fatal("missing source folder for", name)
						}
					}
				}
				if len(state.Books) != want || len(state.Files) != want+8 || rejected != 1 || indexed-want != 7 {
					b.Fatal("incorrect catalog size")
				}
				if scenario != "First" && !strings.Contains(log.String(), "153 reused") {
					b.Fatal("unexpected reprocessing")
				}
				if state.SeriesDirectory.Path != "series.html" || state.Manage.Path != "manage.html" || strings.HasPrefix(state.LinkBase, "file:") {
					b.Fatal("missing series, management or relative links")
				}
				if state.Authors.Path != "authors.html" || state.FolderDirectory.Path != "folders.html" {
					b.Fatal("missing author or folder directory")
				}
				folders := string(readFile(b, filepath.Join(opt.output, state.FolderDirectory.Path)))
				checkCompactOutput(b, opt.output, false)
				checkShelf(b, opt.output, "index.html", "", state.Books)
				for _, item := range state.Books {
					if strings.Count(folders, `href="`+item.Detail.Path+`"`) != len(item.Folders) {
						b.Fatal("incorrect folder links for", item.Title)
					}
					if state.AuthorPages[authorPath(item.Author)].Signature == "" {
						b.Fatal("missing shelf for", item.Author)
					}
					if item.Note != "" {
						b.Fatal(item.Note)
					}
					page := string(readFile(b, filepath.Join(opt.output, item.Detail.Path)))
					checkOriginalLink(b, page, opt.output, filepath.Join(opt.input, item.Path))
					if strings.Contains(page, `id="read"`) || state.Files[item.Path].Hash != item.Hash {
						b.Fatal("unexpected preview or source", item.Path)
					}
				}
				if scenario == "AddOne" {
					item := state.Books[state.Files["next.pdf"].Hash]
					checkPDFCover(b, readFile(b, filepath.Join(opt.output, item.CoverPath)))
					if item.IndexedPages != 1 || readPDFIndex(b, opt.output, item)[0] != "Next book" {
						b.Fatal("missing PDF search text")
					}
				}
				opt.audit = true
				check(b, generate(opt, io.Discard))
				b.StartTimer()
			}
		})
	}
}
