package catalog

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

// BenchmarkCatalog times the default linked export. Input preparation,
// link checks, output inspection and the audit are outside the timed interval.
func BenchmarkCatalog(b *testing.B) {
	testutil.QuietBenchmark(b)
	for _, scenario := range []string{"First", "Unchanged", "AddOne"} {
		b.Run(scenario, func(b *testing.B) {
			for b.Loop() {
				b.StopTimer()
				input := b.TempDir()
				inbox, err := os.OpenRoot(input)
				testutil.Check(b, err)
				b.Cleanup(func() { inbox.Close() })
				testutil.CopyCorpus(b, inbox)
				opt := Options{Input: input, Output: b.TempDir(), workers: 4}
				want := 145
				if scenario != "First" {
					testutil.Check(b, Generate(opt, io.Discard))
				}
				if scenario == "AddOne" {
					pdf := testutil.PDFStreams("Next", "0.9 0.2 0.05 rg 0 0 180 240 re f\n0 0 0 rg BT /F1 12 Tf 12 200 Td (Next book) Tj ET\n")
					testutil.Check(b, inbox.WriteFile("next.pdf", pdf, 0444))
					want++
				}
				var log bytes.Buffer
				b.StartTimer()
				err = Generate(opt, &log)
				b.StopTimer()
				testutil.Check(b, err)
				var state catalogState
				testutil.Check(b, json.Unmarshal(testutil.ReadFile(b, filepath.Join(opt.Output, catalogManifest)), &state))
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
				folders := string(testutil.ReadFile(b, filepath.Join(opt.Output, state.FolderDirectory.Path)))
				testutil.CheckCompactOutput(b, opt.Output, false)
				checkShelf(b, opt.Output, "index.html", "", state.Books)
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
					page := string(testutil.ReadFile(b, filepath.Join(opt.Output, item.Detail.Path)))
					checkOriginalLink(b, page, opt.Output, filepath.Join(opt.Input, item.Path))
					if strings.Contains(page, `id="read"`) || state.Files[item.Path].Hash != item.Hash {
						b.Fatal("unexpected preview or source", item.Path)
					}
				}
				if scenario == "AddOne" {
					item := state.Books[state.Files["next.pdf"].Hash]
					testutil.CheckPDFCover(b, testutil.ReadFile(b, filepath.Join(opt.Output, item.CoverPath)))
					if item.IndexedPages != 1 || readPDFIndex(b, opt.Output, item)[0] != "Next book" {
						b.Fatal("missing PDF search text")
					}
				}
				opt.Audit = true
				testutil.Check(b, Generate(opt, io.Discard))
				b.StartTimer()
			}
		})
	}
}
