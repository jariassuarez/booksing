package testutil

import "testing"

// The small BIFF fixture was saved by LibreOffice from a two-column table
// (Period, Value) with sample title, author and subject properties.
func OfficeFiles(t testing.TB) map[string][]byte {
	t.Helper()
	files := map[string][]byte{"xls": ReadFile(t, "../../testdata/office/Sample.xls")}
	for _, format := range []string{"docx", "xlsx", "xlsm"} {
		entries := []Entry{
			{"[Content_Types].xml", []byte(`<Types/>`)},
			{"docProps/app.xml", []byte(`<Properties><Company>Wind Press</Company><Pages>8</Pages></Properties>`)},
		}
		if format == "docx" {
			entries = append(entries,
				Entry{"word/document.xml", []byte(`<w:document xmlns:w="urn:word"><w:body><w:p><w:r><w:t>Private body</w:t></w:r></w:p></w:body></w:document>`)},
				Entry{"docProps/core.xml", []byte(`<cp:coreProperties xmlns:cp="urn:props" xmlns:dc="urn:dc"><dc:title>Design guide</dc:title><dc:language>en-US</dc:language><dc:creator>Ramos, Ana</dc:creator><dc:description>Paris &amp; Madrid</dc:description></cp:coreProperties>`)},
				Entry{"docProps/thumbnail.png", PageImage(t, 6)})
		} else {
			entries = append(entries,
				Entry{"xl/workbook.xml", []byte(`<workbook><sheets><sheet name="Costs" sheetId="1" id="rId1"/></sheets></workbook>`)},
				Entry{"xl/worksheets/sheet1.xml", []byte(`<worksheet><sheetData><row r="7"><c r="B7" t="inlineStr"><is><t>Private body</t></is></c></row></sheetData></worksheet>`)})
			if format == "xlsm" {
				entries = append(entries, Entry{"xl/vbaProject.bin", []byte("opaque binary")})
			}
		}
		files[format] = MakeZIP(t, entries)
	}
	return files
}
