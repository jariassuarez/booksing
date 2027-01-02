package catalog

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

func TestOfficeCatalog(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	folder := filepath.Join(input, "Work", "Archive")
	testutil.Check(t, os.MkdirAll(folder, 0700))
	files := testutil.OfficeFiles(t)
	for format, data := range files {
		testutil.Check(t, os.WriteFile(filepath.Join(folder, "Costs."+strings.ToUpper(format)), data, 0600))
		testutil.Check(t, os.WriteFile(filepath.Join(folder, "~$Costs."+format), []byte("lock"), 0600))
	}
	testutil.Check(t, os.WriteFile(filepath.Join(input, "Other.docx"), files["docx"], 0600))
	args := []string{"-input", input, "-output", output, "-readers", "-lang", "en"}
	testutil.Check(t, RunCLI(args, io.Discard))
	state := readCatalog(t, output)
	if len(state.Files) != 5 || len(state.Books) != 4 {
		t.Fatalf("unexpected Office files %v", state.Files)
	}
	index := string(testutil.ReadFile(t, filepath.Join(output, "index.html")))
	for _, b := range state.Books {
		if !bytes.Equal(testutil.ReadFile(t, filepath.Join(input, b.Path)), files[b.Format]) ||
			!strings.Contains(index, `data-kind="`+b.Format+`"`) || b.Folders[len(b.Folders)-1] != "Work/Archive" {
			t.Fatal(b)
		}
		page := string(testutil.ReadFile(t, filepath.Join(output, b.Detail.Path)))
		checkOriginalLink(t, page, output, filepath.Join(input, b.Path))
		if b.PDFText != nil || len(b.Images) != 0 || strings.Contains(page, "Private body") ||
			!strings.Contains(page, `id="read"`) || !strings.Contains(page, "Open original") || b.Office == nil || b.Office.Text == nil {
			t.Fatal("unexpected preview or missing original", b.Path)
		}
		lines := readTextLines(t, output, *b.Office.Text)
		if len(lines) != b.Office.Entries || !strings.Contains(page, "../"+b.Office.Text.Path) {
			t.Fatal("inconsistent Office reader", b.Path, lines)
		}
		switch b.Format {
		case "docx":
			if len(lines) != 1 || lines[0] != "1\tPrivate body" {
				t.Fatal(lines)
			}
			if b.Title != "Design Guide" || b.Author != "Ana Ramos" || b.Description != "Paris & Madrid" ||
				b.Language != "en" || b.Publisher != "Wind Press" || b.Pages != 8 || !b.HasCover || len(b.Folders) != 2 {
				t.Fatal(b)
			}
		case "xls":
			if !strings.Contains(strings.Join(lines, "\n"), "Costs\tA2\tJune") {
				t.Fatal(lines)
			}
			if b.Title != "Libros De Julio" || b.Author != "María Soto" || b.Description != "Colección" {
				t.Fatal(b)
			}
		case "xlsx", "xlsm":
			if len(lines) != 1 || lines[0] != "Costs\tB7\tPrivate body" {
				t.Fatal(lines)
			}
			if b.Title != "Costs" || b.Pages != 0 || b.HasCover {
				t.Fatal(b)
			}
		}
	}
	var log bytes.Buffer
	testutil.Check(t, RunCLI(args, &log))
	if !strings.Contains(log.String(), "5 reused") {
		t.Fatal(log.String())
	}
	testutil.Check(t, RunCLI(append(args, "-audit"), io.Discard))
	testutil.CheckCompactOutput(t, output, true)
}

func TestOfficeTextUpgradeAndRepair(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	data := testutil.OfficeFiles(t)["docx"]
	for _, name := range []string{"a.docx", "b.docx"} {
		testutil.Check(t, os.WriteFile(filepath.Join(input, name), data, 0600))
	}
	opt := Options{Input: input, Output: output, Lang: "en"}
	testutil.Check(t, Generate(opt, io.Discard))
	state := readCatalog(t, output)
	item := state.Books[state.Files["a.docx"].Hash]
	index := *item.Office.Text
	path := filepath.Join(output, index.Path)
	testutil.Check(t, os.Remove(path))
	item.Office = nil
	state.Books[item.Hash] = item
	raw, err := json.Marshal(state)
	testutil.Check(t, err)
	testutil.Check(t, os.WriteFile(filepath.Join(output, catalogManifest), raw, 0600))
	testutil.Check(t, Generate(opt, io.Discard))
	search := string(testutil.ReadFile(t, filepath.Join(output, "pdf-search.html")))
	if strings.Count(search, "data-index=") != 1 || !strings.Contains(search, index.Path) || !strings.Contains(search, item.Detail.Path) ||
		!strings.Contains(search, `id="sensitive"`) || !strings.Contains(search, `id="whole"`) {
		t.Fatal("missing unique Office result or matching controls")
	}
	before, err := os.Stat(path)
	testutil.Check(t, err)
	opt.LibraryName = "Reading room"
	testutil.Check(t, Generate(opt, io.Discard))
	after, err := os.Stat(path)
	testutil.Check(t, err)
	if !os.SameFile(before, after) {
		t.Fatal("replaced existing text index")
	}
	testutil.Check(t, os.WriteFile(path, []byte("altered"), 0600))
	opt.Audit = true
	if Generate(opt, io.Discard) == nil {
		t.Fatal("missed damaged index")
	}
	opt.Audit, opt.Repair = false, true
	testutil.Check(t, Generate(opt, io.Discard))
	opt.Audit, opt.Repair = true, false
	testutil.Check(t, Generate(opt, io.Discard))
	preserved, err := filepath.Glob(filepath.Join(output, "preserved-*", "*.js"))
	testutil.Check(t, err)
	if len(preserved) != 1 || string(testutil.ReadFile(t, preserved[0])) != "altered" || readTextLines(t, output, index)[0] != "1\tPrivate body" {
		t.Fatal("repair failed to preserve and restore text")
	}
}
