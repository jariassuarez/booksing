package main

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"html/template"
	"io"
	"path/filepath"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
	"golang.org/x/text/collate"
)

func (c *catalog) preparePDFSearch() error {
	if c.options.noPDFText {
		if c.options.ocr {
			return errors.New("-ocr requires -pdf-text")
		}
		return nil
	}
	c.pdfMode = "text"
	if c.options.ocr {
		ocr, languages, err := localOCR(c.options.lang)
		if err != nil {
			return err
		}
		c.ocr, c.pdfMode = ocr, "ocr-"+languages
	}
	return nil
}

func (c *catalog) renderPDF(item *catalogItem, res outcome, im *importer) error {
	old := c.old.Books[item.Hash]
	if res.cached {
		item.CoverDigest = old.CoverDigest
		if c.old.PDFMode == c.pdfMode {
			item.PDFText, item.IndexedPages, item.Note = old.PDFText, old.IndexedPages, old.Note
			return nil
		}
	}
	var pages []string
	var textErr error
	if !res.cached || c.pdfMode != "" {
		file, err := im.inbox.Open(res.path)
		if err != nil {
			return err
		}
		defer file.Close()
		count := 0
		if c.pdfMode != "" {
			count = item.Pages
		}
		var cover []byte
		cover, pages, textErr = pdfcover.Extract(file, item.Size, !res.cached, count, c.ocr)
		if err := im.verifySource(res.source, file); err != nil {
			return err
		}
		if len(cover) > 0 {
			// A distinct path keeps thumbnails from previous encoders intact.
			a, err := c.write("covers/"+item.Hash+"-p.jpg", cover, "")
			if err != nil {
				return err
			}
			item.HasCover, item.CoverPath, item.CoverDigest = true, a.Path, a.Digest
		}
	}
	if !item.HasCover {
		item.Note = c.options.lang.text("No se pudo generar la portada. Puedes abrir el PDF.", "Cover unavailable. You can still open the PDF.")
	}
	if c.pdfMode == "" {
		return nil
	}
	for _, page := range pages {
		if page != "" {
			item.IndexedPages++
		}
	}
	if textErr != nil {
		item.Note = strings.TrimSpace(item.Note + c.options.lang.text(" No se pudo indexar todo el PDF.", " Could not index the entire PDF."))
	} else if c.ocr == nil && item.IndexedPages == 0 {
		item.Note = strings.TrimSpace(item.Note + c.options.lang.text(" Sin texto. Prueba el OCR local.", " No text found. Try local OCR."))
	}
	if item.IndexedPages == 0 {
		return nil
	}
	data, err := encodePages(pages)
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
// enters the script, never PDF content or filenames. Each normalized line
// represents one physical page, including empty pages.
func encodePages(pages []string) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString(`document.currentScript.pdfData="`)
	encoded := base64.NewEncoder(base64.StdEncoding, &buf)
	compressed := gzip.NewWriter(encoded)
	for i, page := range pages {
		if i != 0 {
			if _, err := compressed.Write([]byte{'\n'}); err != nil {
				return nil, err
			}
		}
		if _, err := io.WriteString(compressed, page); err != nil {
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

type pdfSource struct {
	*catalogItem
	Original template.URL
}

type pdfDirectory struct {
	Documents                  []pdfSource
	Total, IndexedPages, Pages int
	OCR                        bool
	Options                    filterOptions
}

func (c *catalog) renderPDFSearch(books []*catalogItem, next *catalogState, order *collate.Collator) (bool, error) {
	directory := pdfDirectory{OCR: c.ocr != nil}
	for _, item := range books {
		if c.pdfMode == "" || item.Format != "pdf" {
			continue
		}
		directory.Total++
		directory.Pages += item.Pages
		if item.PDFText != nil {
			directory.IndexedPages += item.IndexedPages
			directory.Documents = append(directory.Documents, pdfSource{
				catalogItem: item,
				Original:    originalURL(filepath.Join(next.Source, item.Path)),
			})
		}
	}
	if directory.Total == 0 && c.old.PDFSearch.Path == "" {
		return false, nil
	}
	if len(directory.Documents) > 0 {
		directory.Options = c.options.lang.filters("pdf", books, order)
	}
	var err error
	next.PDFSearch, err = c.html("pdf-search.html", "pdfSearch", directory, c.old.PDFSearch.Digest)
	return directory.Total > 0, err
}
