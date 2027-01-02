package importer

import (
	"bytes"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

func TestOfficeParts(t *testing.T) {
	files := testutil.OfficeFiles(t)
	for name, data := range map[string][]byte{
		"wrong.docx": files["xlsx"], "wrong.xlsx": files["docx"], "wrong.xls": files["xlsx"],
		"short.xls": files["xls"][:100], "bad.xlsm": []byte("no zip"),
		"missing.docx": testutil.MakeZIP(t, []testutil.Entry{{Name: "word/document.xml", Data: []byte("<document/>")}}),
		"bad.xlsx":     testutil.MakeZIP(t, []testutil.Entry{{Name: "[Content_Types].xml", Data: nil}, {Name: "xl/workbook.xml", Data: []byte("<other/>")}}),
	} {
		if _, _, err := parseBook(bytes.NewReader(data), int64(len(data)), name); err == nil {
			t.Error("accepted", name)
		}
	}
	data := testutil.MakeZIP(t, []testutil.Entry{
		{Name: "[Content_Types].xml", Data: []byte("<Types/>")}, {Name: "xl/workbook.xml", Data: []byte("<workbook/>")},
		{Name: "docProps/core.xml", Data: []byte("<props><title>" + strings.Repeat("x", 512<<10) + "</title></props>")},
		{Name: "docProps/app.xml", Data: []byte("<invalid")}, {Name: "docProps/thumbnail.jpeg", Data: []byte("invalid")},
	})
	b, cover, err := parseBook(bytes.NewReader(data), int64(len(data)), "sample.xlsx")
	testutil.Check(t, err)
	if b.Title != "" || b.Publisher != "" || len(cover) > 0 {
		t.Fatal("invalid optional metadata should be ignored")
	}
}
