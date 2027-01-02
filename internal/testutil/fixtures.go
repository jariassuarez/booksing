package testutil

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"testing"
)

func Check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func ReadFile(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	Check(t, err)
	return data
}

func MakePDF(title string) []byte {
	return ColorPDF(title, "0.9 0.2 0.05")
}

// Give each page a distinct color so tests can identify the rendered page.
func ColorPDF(title string, colors ...string) []byte {
	streams := make([]string, len(colors))
	for i, rgb := range colors {
		streams[i] = rgb + " rg 0 0 180 240 re f\n"
	}
	return PDFStreams(title, streams...)
}

func PDFStreams(title string, streams ...string) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R /Lang (en-US) >>",
		"",
		fmt.Sprintf("<< /Title (%s) /Author (Sam Example) /Subject (A short note) >>", title),
	}
	var kids bytes.Buffer
	for _, content := range streams {
		fmt.Fprintf(&kids, "%d 0 R ", len(objects)+1)
		objects = append(objects,
			fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 180 240] /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >> >> >> /Contents %d 0 R >>", len(objects)+2),
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(content), content))
	}
	objects[1] = fmt.Sprintf("<< /Type /Pages /Count %d /Kids [%s] >>", len(streams), kids.String())
	var xref bytes.Buffer
	fmt.Fprintf(&xref, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for i, obj := range objects {
		fmt.Fprintf(&xref, "%010d 00000 n \n", buf.Len())
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	offset := buf.Len()
	buf.Write(xref.Bytes())
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R /Info 3 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, offset)
	return buf.Bytes()
}

func CheckPDFCover(t testing.TB, data []byte) {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(data))
	Check(t, err)
	if got := img.Bounds().Size(); got != image.Pt(480, 640) {
		t.Fatal(got)
	}
	r, g, b, _ := img.At(240, 320).RGBA()
	if r < 54000 || g < 9000 || g > 17000 || b > 6000 {
		t.Fatalf("expected orange first page, got %d %d %d", r, g, b)
	}
}

type Entry struct {
	Name string
	Data []byte
}

func MakeZIP(t testing.TB, entries []Entry) []byte {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, e := range entries {
		w, err := z.Create(e.Name)
		Check(t, err)
		_, err = w.Write(e.Data)
		Check(t, err)
	}
	Check(t, z.Close())
	return buf.Bytes()
}

// A single-volume RAR 4 archive with uncompressed files. No external
// archiver or copyrighted test comics are needed.
func MakeRAR(entries []Entry) []byte {
	var buf bytes.Buffer
	buf.WriteString("Rar!\x1a\x07\x00")
	block := func(kind byte, flags uint16, fields []byte) {
		h := []byte{kind}
		h = binary.LittleEndian.AppendUint16(h, flags)
		h = binary.LittleEndian.AppendUint16(h, uint16(len(fields)+7))
		h = append(h, fields...)
		buf.Write(binary.LittleEndian.AppendUint16(nil, uint16(crc32.ChecksumIEEE(h))))
		buf.Write(h)
	}
	block(0x73, 0, make([]byte, 6))
	for _, e := range entries {
		f := binary.LittleEndian.AppendUint32(nil, uint32(len(e.Data)))
		f = binary.LittleEndian.AppendUint32(f, uint32(len(e.Data)))
		f = append(f, 2)
		f = binary.LittleEndian.AppendUint32(f, crc32.ChecksumIEEE(e.Data))
		f = append(f, 0, 0, 0, 0, 20, 0x30)
		f = binary.LittleEndian.AppendUint16(f, uint16(len(e.Name)))
		f = binary.LittleEndian.AppendUint32(f, 0x20)
		block(0x74, 0x8000, append(f, e.Name...))
		buf.Write(e.Data)
	}
	block(0x7b, 0, nil)
	return buf.Bytes()
}

func PageImage(t testing.TB, number uint8) []byte {
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	img.Set(0, 0, color.RGBA{R: number, B: 145, A: 255})
	var buf bytes.Buffer
	Check(t, png.Encode(&buf, img))
	return buf.Bytes()
}

func ComicEntries(t testing.TB) []Entry {
	return []Entry{
		{"10.png", PageImage(t, 10)},
		{"ComicInfo.xml", []byte(`<ComicInfo><Title>Deep Space</Title><Series>Orbit</Series><Number>2</Number><Writer>Lee Moon</Writer><LanguageISO>en</LanguageISO></ComicInfo>`)},
		{"2.png", PageImage(t, 2)},
		{"1.png", PageImage(t, 1)},
		{"__MACOSX/0.jpg", []byte("ignore")},
	}
}
