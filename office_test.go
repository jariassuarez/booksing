package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The small BIFF fixture was saved by LibreOffice from a two-column table
// (Period, Value) with sample title, author and subject properties.
func officeFiles(t testing.TB) map[string][]byte {
	t.Helper()
	files := map[string][]byte{"xls": readFile(t, "testdata/office/Sample.xls")}
	for _, format := range []string{"docx", "xlsx", "xlsm"} {
		entries := []testEntry{
			{"[Content_Types].xml", []byte(`<Types/>`)},
			{"docProps/app.xml", []byte(`<Properties><Company>Wind Press</Company><Pages>8</Pages></Properties>`)},
		}
		if format == "docx" {
			entries = append(entries,
				testEntry{"word/document.xml", []byte(`<w:document xmlns:w="urn:word"><w:body><w:p><w:r><w:t>Private body</w:t></w:r></w:p></w:body></w:document>`)},
				testEntry{"docProps/core.xml", []byte(`<cp:coreProperties xmlns:cp="urn:props" xmlns:dc="urn:dc"><dc:title>Design guide</dc:title><dc:language>en-US</dc:language><dc:creator>Ramos, Ana</dc:creator><dc:description>Paris &amp; Madrid</dc:description></cp:coreProperties>`)},
				testEntry{"docProps/thumbnail.png", pageImage(t, 6)})
		} else {
			entries = append(entries,
				testEntry{"xl/workbook.xml", []byte(`<workbook><sheets><sheet name="Costs" sheetId="1" id="rId1"/></sheets></workbook>`)},
				testEntry{"xl/worksheets/sheet1.xml", []byte(`<worksheet><sheetData><row r="7"><c r="B7" t="inlineStr"><is><t>Private body</t></is></c></row></sheetData></worksheet>`)})
			if format == "xlsm" {
				entries = append(entries, testEntry{"xl/vbaProject.bin", []byte("opaque binary")})
			}
		}
		files[format] = makeZIP(t, entries)
	}
	return files
}

func TestOfficeCatalog(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	folder := filepath.Join(input, "Work", "Archive")
	check(t, os.MkdirAll(folder, 0700))
	files := officeFiles(t)
	for format, data := range files {
		check(t, os.WriteFile(filepath.Join(folder, "Costs."+strings.ToUpper(format)), data, 0600))
		check(t, os.WriteFile(filepath.Join(folder, "~$Costs."+format), []byte("lock"), 0600))
	}
	check(t, os.WriteFile(filepath.Join(input, "Other.docx"), files["docx"], 0600))
	args := []string{"-input", input, "-output", output, "-readers", "-lang", "en"}
	check(t, run(args, io.Discard))
	state := readCatalog(t, output)
	if len(state.Files) != 5 || len(state.Books) != 4 {
		t.Fatalf("unexpected Office files %v", state.Files)
	}
	index := string(readFile(t, filepath.Join(output, "index.html")))
	for _, b := range state.Books {
		if !bytes.Equal(readFile(t, filepath.Join(input, b.Path)), files[b.Format]) ||
			!strings.Contains(index, `data-kind="`+b.Format+`"`) || b.Folders[len(b.Folders)-1] != "Work/Archive" {
			t.Fatal(b)
		}
		page := string(readFile(t, filepath.Join(output, b.Detail.Path)))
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
	check(t, run(args, &log))
	if !strings.Contains(log.String(), "5 reused") {
		t.Fatal(log.String())
	}
	check(t, run(append(args, "-audit"), io.Discard))
	checkCompactOutput(t, output, true)
}

func TestOfficeParts(t *testing.T) {
	files := officeFiles(t)
	for name, data := range map[string][]byte{
		"wrong.docx": files["xlsx"], "wrong.xlsx": files["docx"], "wrong.xls": files["xlsx"],
		"short.xls": files["xls"][:100], "bad.xlsm": []byte("no zip"),
		"missing.docx": makeZIP(t, []testEntry{{"word/document.xml", []byte("<document/>")}}),
		"bad.xlsx":     makeZIP(t, []testEntry{{"[Content_Types].xml", nil}, {"xl/workbook.xml", []byte("<other/>")}}),
	} {
		if _, _, err := parseBook(bytes.NewReader(data), int64(len(data)), name); err == nil {
			t.Error("accepted", name)
		}
	}
	data := makeZIP(t, []testEntry{
		{"[Content_Types].xml", []byte("<Types/>")}, {"xl/workbook.xml", []byte("<workbook/>")},
		{"docProps/core.xml", []byte("<props><title>" + strings.Repeat("x", 512<<10) + "</title></props>")},
		{"docProps/app.xml", []byte("<invalid")}, {"docProps/thumbnail.jpeg", []byte("invalid")},
	})
	b, cover, err := parseBook(bytes.NewReader(data), int64(len(data)), "sample.xlsx")
	check(t, err)
	if b.Title != "" || b.Publisher != "" || len(cover) > 0 {
		t.Fatal("invalid optional metadata should be ignored")
	}
}

func TestOfficeTextUpgradeAndRepair(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	data := officeFiles(t)["docx"]
	for _, name := range []string{"a.docx", "b.docx"} {
		check(t, os.WriteFile(filepath.Join(input, name), data, 0600))
	}
	opt := options{input: input, output: output, lang: "en"}
	check(t, generate(opt, io.Discard))
	state := readCatalog(t, output)
	item := state.Books[state.Files["a.docx"].Hash]
	index := *item.Office.Text
	path := filepath.Join(output, index.Path)
	check(t, os.Remove(path))
	item.Office = nil
	state.Books[item.Hash] = item
	raw, err := json.Marshal(state)
	check(t, err)
	check(t, os.WriteFile(filepath.Join(output, catalogManifest), raw, 0600))
	check(t, generate(opt, io.Discard))
	search := string(readFile(t, filepath.Join(output, "pdf-search.html")))
	if strings.Count(search, "data-index=") != 1 || !strings.Contains(search, index.Path) || !strings.Contains(search, item.Detail.Path) ||
		!strings.Contains(search, `id="sensitive"`) || !strings.Contains(search, `id="whole"`) {
		t.Fatal("missing unique Office result or matching controls")
	}
	before, err := os.Stat(path)
	check(t, err)
	opt.libraryName = "Reading room"
	check(t, generate(opt, io.Discard))
	after, err := os.Stat(path)
	check(t, err)
	if !os.SameFile(before, after) {
		t.Fatal("replaced existing text index")
	}
	check(t, os.WriteFile(path, []byte("altered"), 0600))
	opt.audit = true
	if generate(opt, io.Discard) == nil {
		t.Fatal("missed damaged index")
	}
	opt.audit, opt.repair = false, true
	check(t, generate(opt, io.Discard))
	opt.audit, opt.repair = true, false
	check(t, generate(opt, io.Discard))
	preserved, err := filepath.Glob(filepath.Join(output, "preserved-*", "*.js"))
	check(t, err)
	if len(preserved) != 1 || string(readFile(t, preserved[0])) != "altered" || readTextLines(t, output, index)[0] != "1\tPrivate body" {
		t.Fatal("repair failed to preserve and restore text")
	}
}
