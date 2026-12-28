package officetext

import (
	"archive/zip"
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

func extractParts(t *testing.T, format string, parts map[string]string) ([]string, error) {
	t.Helper()
	var data bytes.Buffer
	w := zip.NewWriter(&data)
	for name, xml := range parts {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(xml)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return Extract(bytes.NewReader(data.Bytes()), int64(data.Len()), format)
}

func TestWordParagraphs(t *testing.T) {
	got, err := extractParts(t, "docx", map[string]string{"word/document.xml": `<w:document xmlns:w="urn:word"><w:body>
<w:p><w:r><w:t>Caf</w:t></w:r><w:r><w:t>é</w:t><w:tab/><w:t>&amp; tea</w:t></w:r></w:p>
<w:p/><w:tbl><w:tr><w:tc><w:p><w:del><w:r><w:t>deleted</w:t></w:r></w:del><w:r><w:t>Price</w:t><w:br/><w:t>&lt;3</w:t></w:r></w:p></w:tc></w:tr></w:tbl>
</w:body></w:document>`})
	if err != nil || !slices.Equal(got, []string{"1\tCafé & tea", "3\tPrice <3"}) {
		t.Fatal(got, err)
	}
}

func TestExcelWorksheets(t *testing.T) {
	files := map[string]string{
		"xl/workbook.xml":            `<workbook xmlns:r="urn:relations"><sheets><sheet name="Budget" r:id="A"/><sheet name="Notes" r:id="B"/><sheet name="Skip" r:id="C"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships><Relationship Id="A" Target="/xl/worksheets/sheet2.xml"/><Relationship Id="B" Target="worksheets/sheet1.xml"/><Relationship Id="C" TargetMode="External" Target="worksheets/external.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>unused</t></si><si><r><t>Ca</t></r><r><t>fé</t></r><rPh><t>omit</t></rPh></si></sst>`,
		"xl/worksheets/sheet2.xml":   `<worksheet><sheetData><row r="7"><c r="Z7" t="s"><v>1</v></c><c><f>2+3</f><v>5</v></c><c t="b"><v>1</v></c><c><f>1+2</f></c></row></sheetData></worksheet>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row><c r="C3" t="inlineStr"><is><t>July</t></is></c></row></sheetData></worksheet>`,
		"xl/worksheets/external.xml": `<worksheet><row><c><v>ignored</v></c></row></worksheet>`,
		"xl/vbaProject.bin":          "unused",
	}
	for _, format := range []string{"xlsx", "xlsm"} {
		got, err := extractParts(t, format, files)
		if err != nil || !slices.Equal(got, []string{"Budget\tZ7\tCafé", "Budget\tAA7\t5", "Budget\tAB7\tTRUE", "Notes\tC3\tJuly"}) {
			t.Fatal(got, err)
		}
	}
	files["xl/worksheets/sheet1.xml"] = `<worksheet><row><c t="s"><v>999</v></c></row></worksheet>`
	got, err := extractParts(t, "xlsx", files)
	if !errors.Is(err, errInvalid) || len(got) != 3 {
		t.Fatal(got, err)
	}
}

func TestBIFFContinuation(t *testing.T) {
	rest := records{0x3c, 0, 5, 0, 1, 'f', 0, 0xe9, 0}
	s := biffString{[]byte{4, 0, 0, 'C', 'a'}, &rest}
	if got, err := s.read(); err != nil || got != "Café" || len(rest) != 0 {
		t.Fatal(got, err)
	}
	truncated := biffString{[]byte{3, 0, 1, 'a'}, &rest}
	if _, err := truncated.read(); err == nil {
		t.Fatal("read an incomplete wide string")
	}
}

func TestOfficeLimits(t *testing.T) {
	got, err := extractParts(t, "docx", map[string]string{"word/document.xml": "<document><p><t>Hello</t></p><p><t>" + strings.Repeat("x", 1+512<<10) + "</t></p></document>"})
	if !errors.Is(err, errLimit) || !slices.Equal(got, []string{"1\tHello"}) {
		t.Fatal(len(got), err)
	}
}
