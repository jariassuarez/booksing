package importer

import (
	"archive/zip"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf16"

	"github.com/jariassuarez/booksing/v12/internal/media"
	"github.com/richardlehane/mscfb"
	"golang.org/x/text/encoding/charmap"
)

// Read properties and a packaged thumbnail only. Never follow external
// relationships or load workbook data, formulas, scripts or embedded objects.
func readOffice(r io.ReaderAt, b *Book) ([]byte, error) {
	z, err := zip.NewReader(r, b.Size)
	if err != nil {
		return nil, err
	}
	main, root := "xl/workbook.xml", "workbook"
	if b.Format == "docx" {
		main, root = "word/document.xml", "document"
	}
	parts := make(map[string]*zip.File)
	for _, f := range z.File {
		switch f.Name {
		case main, "[Content_Types].xml", "docProps/core.xml", "docProps/app.xml",
			"docProps/thumbnail.jpeg", "docProps/thumbnail.jpg", "docProps/thumbnail.png":
			if parts[f.Name] != nil {
				return nil, fmt.Errorf("duplicate Office part %q", f.Name)
			}
			parts[f.Name] = f
		}
	}
	if parts["[Content_Types].xml"] == nil || parts[main] == nil {
		return nil, fmt.Errorf("missing %s package parts", b.Format)
	}
	f, err := parts[main].Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// The body can be very large. Only inspect the start of the main part.
	decoder := xml.NewDecoder(io.LimitReader(f, 128<<10))
	for {
		token, err := decoder.Token()
		if err != nil {
			return nil, fmt.Errorf("invalid %s: %w", main, err)
		}
		if start, ok := token.(xml.StartElement); ok {
			if start.Name.Local != root {
				return nil, fmt.Errorf("expected %s in %s", root, main)
			}
			break
		}
	}
	var core struct {
		Title       string `xml:"title"`
		Creator     string `xml:"creator"`
		Description string `xml:"description"`
		Subject     string `xml:"subject"`
		Language    string `xml:"language"`
	}
	if xml.Unmarshal(officePart(parts["docProps/core.xml"], 512<<10), &core) == nil {
		b.Title, b.Author, b.Language = core.Title, core.Creator, core.Language
		b.Description = strings.TrimSpace(core.Description)
		if b.Description == "" {
			b.Description = strings.TrimSpace(core.Subject)
		}
	}
	var app struct {
		Company string
		Pages   int
	}
	if xml.Unmarshal(officePart(parts["docProps/app.xml"], 512<<10), &app) == nil {
		b.Publisher = strings.TrimSpace(app.Company)
		if b.Format == "docx" && app.Pages > 0 {
			b.Pages = app.Pages
		}
	}
	for _, ext := range []string{"jpeg", "jpg", "png"} {
		if data := officePart(parts["docProps/thumbnail."+ext], media.MaxImage); media.ImageExt(data) != "" {
			return data, nil
		}
	}
	return nil, nil
}

func officePart(part *zip.File, limit int64) []byte {
	if part == nil || part.UncompressedSize64 > uint64(limit) {
		return nil
	}
	f, err := part.Open()
	if err != nil {
		return nil
	}
	defer f.Close()
	data, _ := media.Read(f, int64(part.UncompressedSize64), limit)
	return data
}

// Excel 97–2003 stores BIFF records and summary properties in separate streams.
func readXLS(r io.ReaderAt, b *Book) error {
	doc, err := mscfb.New(io.NewSectionReader(r, 0, b.Size))
	if err != nil {
		return err
	}
	var workbook bool
	for _, stream := range doc.File {
		if len(stream.Path) > 0 || stream.FileInfo().IsDir() {
			continue
		}
		switch stream.Name {
		case "Workbook", "Book":
			var bof [8]byte
			if _, err := io.ReadFull(stream, bof[:]); err == nil &&
				binary.LittleEndian.Uint16(bof[:]) == 0x0809 && binary.LittleEndian.Uint16(bof[6:]) == 5 {
				workbook = true
			}
		case "SummaryInformation":
			if data, err := media.Read(stream, stream.Size, 512<<10); err == nil {
				fields := summaryStrings(data)
				b.Title, b.Author, b.Description = fields[2], fields[4], fields[6]
				if b.Description == "" {
					b.Description = fields[3]
				}
			}
		}
	}
	if !workbook {
		return errors.New("missing Excel workbook stream")
	}
	return nil
}

// Read just the simple strings in the first OLE summary property set. Offset
// tables and lengths are untrusted. Ignore invalid or unsupported metadata.
func summaryStrings(data []byte) (out [7]string) {
	u32 := binary.LittleEndian.Uint32
	if len(data) < 48 || binary.LittleEndian.Uint16(data) != 0xfffe {
		return
	}
	start := u32(data[44:])
	if start > uint32(len(data)-8) {
		return
	}
	set := data[start:]
	count := u32(set[4:])
	if count > uint32((len(set)-8)/8) || count > 256 {
		return
	}
	var fields [7][]byte
	for i := uint32(0); i < count; i++ {
		entry := set[8+i*8:]
		id, offset := u32(entry), u32(entry[4:])
		if id < uint32(len(fields)) && offset <= uint32(len(set)-8) {
			fields[id] = set[offset:]
		}
	}
	var code uint16
	if fields[1] != nil {
		code = binary.LittleEndian.Uint16(fields[1][4:])
	}
	for _, id := range []int{2, 3, 4, 6} {
		p := fields[id]
		if p == nil {
			continue
		}
		kind, n := u32(p), u32(p[4:])
		body := p[8:]
		if kind == 31 && n <= uint32(len(body)/2) {
			n *= 2
		} else if kind != 30 || n > uint32(len(body)) {
			continue
		}
		body = body[:n]
		switch {
		case kind == 31 || code == 1200:
			units := make([]uint16, len(body)/2)
			for i := range units {
				units[i] = binary.LittleEndian.Uint16(body[2*i:])
			}
			out[id] = string(utf16.Decode(units))
		case code == 1252 || code == 0:
			out[id], _ = charmap.Windows1252.NewDecoder().String(string(body))
		case code == 65001:
			out[id] = strings.ToValidUTF8(string(body), "")
		}
		out[id] = strings.TrimSpace(strings.TrimRight(out[id], "\x00"))
	}
	return
}
