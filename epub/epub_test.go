package epub

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"os"
	"testing"
)

func BenchmarkParseFile(b *testing.B) {
	const file = "../testdata/import/odd-collection/A_G_Barnett-A_Staged_Death_A_Brock_Poole.epub"
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		book, cover, err := ParseFile(file)
		if err != nil || book.Title == "" || !book.HasCover || len(cover) == 0 {
			b.Fatalf("expected metadata and cover, got book=%+v err=%v", book, err)
		}
	}
}

func TestMetadataAndOriginalJPEG(t *testing.T) {
	const file = "../testdata/import/odd-collection/A_G_Barnett-A_Staged_Death_A_Brock_Poole.epub"
	b, cover, err := ParseFile(file)
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	original, err := fs.ReadFile(&z.Reader, "cover.jpeg")
	if err != nil {
		t.Fatal(err)
	}
	if !b.HasCover || b.CoverExt != ".jpg" || !bytes.Equal(cover, original) {
		t.Fatal("cover was changed")
	}
}

func TestEPUB3(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	png, err := os.ReadFile("../web/public/book.png")
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{
		"META-INF/container.xml": []byte(`<container><rootfiles><rootfile full-path="Book/file.opf"/></rootfiles></container>`),
		"Book/file.opf": []byte(`<package xmlns:dc="example" xmlns:opf="example"><metadata>
		<dc:title>First</dc:title><dc:title>Second</dc:title>
		<dc:date>2001</dc:date><dc:date opf:event="publication">2020-05-01</dc:date>
		<dc:identifier>urn:isbn:9780306406157</dc:identifier>
		<meta id="s" property="belongs-to-collection">Series</meta>
		<meta refines="#s" property="group-position">1.5</meta></metadata>
		<manifest><item properties="cover-image" href="../Art/first%20page.png"/></manifest></package>`),
		"Art/first page.png": png,
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	b, cover, err := Parse(bytes.NewReader(buf.Bytes()), int64(buf.Len()), "fallback")
	if err != nil {
		t.Fatal(err)
	}
	if b.Title != "First" || b.ISBN != "9780306406157" || b.Series != "Series" || b.SeriesIndex != 1.5 || b.PublishDate.Year() != 2020 || !bytes.Equal(png, cover) {
		t.Fatalf("unexpected metadata: %+v", b)
	}
}
