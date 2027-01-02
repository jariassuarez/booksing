package catalog

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"html/template"
	"io"
	"path/filepath"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
	"golang.org/x/text/collate"
)

func (c *catalog) preparePDFSearch() error {
	c.pdfMode = "text"
	if c.options.OCR {
		ocr, languages, err := localOCR(c.options.Context, c.options.Lang)
		if err != nil {
			return err
		}
		c.ocr, c.pdfMode = ocr, "ocr-"+languages
	}
	return nil
}

func (c *catalog) renderPDF(item *catalogItem, res importer.Outcome, im *importer.Scanner) error {
	old := c.old.Books[item.Hash]
	old.restoreSource()
	if res.Cached {
		item.CoverDigest = old.CoverDigest
		if c.old.PDFMode == c.pdfMode && (old.Note == "" || c.old.Language == c.options.Lang) {
			item.SearchFilter = old.SearchFilter
			item.PDFText, item.IndexedPages, item.Note = old.PDFText, old.IndexedPages, old.Note
			return nil
		}
	}
	file, err := im.Inbox.Open(res.Path)
	if err != nil {
		return err
	}
	defer file.Close()
	report := func(done, total int, ocr bool) {
		if ocr {
			c.options.report("OCR · páginas completadas", "OCR · pages completed", done, total, item.Title)
		} else {
			c.options.report("Páginas PDF", "PDF pages", done, total, item.Title)
		}
	}
	cover, pages, textErr := pdfcover.ExtractProgress(c.options.Context, file, item.Size, !res.Cached, item.Pages, c.ocr, report)
	if err := c.options.canceled(); err != nil {
		return err
	}
	if err := im.VerifySource(res.Source, file); err != nil {
		return err
	}
	if len(cover) > 0 {
		a, err := c.write("covers/"+item.Hash+"-p.jpg", cover, "")
		if err != nil {
			return err
		}
		item.HasCover, item.CoverPath, item.CoverDigest = true, a.Path, a.Digest
	}
	if !item.HasCover {
		item.Note = c.options.Lang.Text("No se pudo generar la portada. Puedes abrir el PDF.", "Cover unavailable. You can still open the PDF.")
	}
	for _, page := range pages {
		if page != "" {
			item.IndexedPages++
		}
	}
	if textErr != nil {
		item.Note = strings.TrimSpace(item.Note + c.options.Lang.Text(" No se pudo indexar todo el PDF.", " Could not index the entire PDF."))
	} else if c.ocr == nil && item.IndexedPages == 0 {
		item.Note = strings.TrimSpace(item.Note + c.options.Lang.Text(" Sin texto. Prueba el OCR local.", " No text found. Try local OCR."))
	}
	if item.IndexedPages == 0 {
		return nil
	}
	item.SearchFilter = searchFilter(pages)
	data, err := encodeLines(pages)
	if err != nil {
		return err
	}
	path := "pdf-text/" + item.Hash + "-" + c.pdfMode + ".js"
	var previous string
	if old.PDFText != nil && old.PDFText.Path == path {
		previous = old.PDFText.Digest
	}
	index, err := c.write(path, data, previous)
	item.PDFText = &index
	return err
}

// Local HTML can load sibling scripts directly from file URLs. Only base64
// enters the script. Keep the original pdfData field so existing PDF
// indexes remain reusable. Each line is a physical PDF page (including
// blanks), a Word paragraph or a spreadsheet cell with its location.
func encodeLines(lines []string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`document.currentScript.pdfData="`)
	encoded := base64.NewEncoder(base64.StdEncoding, &buf)
	compressed := gzip.NewWriter(encoded)
	for i, line := range lines {
		if i != 0 {
			if _, err := compressed.Write([]byte{'\n'}); err != nil {
				return nil, err
			}
		}
		if _, err := io.WriteString(compressed, line); err != nil {
			return nil, err
		}
	}
	if err := compressed.Close(); err != nil {
		return nil, err
	}
	if err := encoded.Close(); err != nil {
		return nil, err
	}
	buf.WriteString(`"`)
	return buf.Bytes(), nil
}

type textSource struct {
	*catalogItem
	Original template.URL
	Index    string
}

type textDirectory struct {
	Documents                  []textSource
	Total, IndexedPages, Pages int
	OCR                        bool
	Options                    filterOptions
}

func (c *catalog) renderTextSearch(books []*catalogItem, next *catalogState, order *collate.Collator) (bool, error) {
	directory := textDirectory{OCR: strings.HasPrefix(next.PDFMode, "ocr-")}
	for _, item := range books {
		if item.Format == "pdf" {
			directory.Pages += item.Pages
			directory.IndexedPages += item.IndexedPages
		} else if !officeFormat(item.Format) && item.EPUB == nil {
			continue
		}
		directory.Total++
		if index := item.textIndex(); index != nil {
			var link template.URL
			if item.Format == "pdf" {
				link = originalLink(c.options.Output, filepath.Join(next.Source, item.Path))
			}
			directory.Documents = append(directory.Documents, textSource{item, link, index.Path})
		}
	}
	if directory.Total == 0 && c.old.TextSearch.Path == "" {
		return false, nil
	}
	if len(directory.Documents) > 0 {
		directory.Options = c.options.Lang.filters("text", books, order)
	}
	// Preserve bookmarked URLs and the manifest key of existing catalogs.
	var err error
	next.TextSearch, err = c.html("pdf-search.html", "textSearch", directory, c.old.TextSearch.Digest)
	return directory.Total > 0, err
}
