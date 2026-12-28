package main

import (
	"bytes"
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
				testEntry{"word/document.xml", []byte(`<w:document xmlns:w="urn:word"><w:body>Private body</w:body></w:document>`)},
				testEntry{"docProps/core.xml", []byte(`<cp:coreProperties xmlns:cp="urn:props" xmlns:dc="urn:dc"><dc:title>Design guide</dc:title><dc:language>en-US</dc:language><dc:creator>Ramos, Ana</dc:creator><dc:description>Paris &amp; Madrid</dc:description></cp:coreProperties>`)},
				testEntry{"docProps/thumbnail.png", pageImage(t, 6)})
		} else {
			entries = append(entries, testEntry{"xl/workbook.xml", []byte(`<workbook/>`)})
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
		checkOriginalLink(t, page, filepath.Join(input, b.Path))
		if b.PDFText != nil || len(b.Images) != 0 || strings.Contains(page, "Private body") ||
			strings.Contains(page, `id="read"`) || !strings.Contains(page, "Open original") {
			t.Fatal("unexpected preview or missing original", b.Path)
		}
		switch b.Format {
		case "docx":
			if b.Title != "Design Guide" || b.Author != "Ana Ramos" || b.Description != "Paris & Madrid" ||
				b.Language != "en" || b.Publisher != "Wind Press" || b.Pages != 8 || !b.HasCover || len(b.Folders) != 2 {
				t.Fatal(b)
			}
		case "xls":
			if b.Title != "Libros De Julio" || b.Author != "María Soto" || b.Description != "Colección" {
				t.Fatal(b)
			}
		case "xlsx", "xlsm":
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
