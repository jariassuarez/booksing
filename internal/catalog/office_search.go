package catalog

import (
	"fmt"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/officetext"
)

// A non-nil reader record also remembers a completed attempt on an empty
// or unreadable document. Metadata-only catalogs have no such record.
type readerIndex struct {
	Text    *artifact `json:",omitempty"`
	Entries int
}

func officeFormat(format string) bool {
	switch format {
	case "docx", "xlsx", "xlsm", "xls":
		return true
	}
	return false
}

func (item catalogItem) textIndex() *artifact {
	if item.EPUB != nil {
		return item.EPUB.Text
	}
	if item.Office != nil {
		return item.Office.Text
	}
	return item.PDFText
}

// Limit the number of large XML parts and shared string tables in memory.
var officeSlots = make(chan struct{}, 2)

func (c *catalog) renderOffice(item *catalogItem, res importer.Outcome, im *importer.Scanner) error {
	old := c.old.Books[item.Hash]
	if res.Cached && old.Office != nil && (old.Note == "" || c.old.Language == c.options.Lang) {
		item.SearchFilter = old.SearchFilter
		item.Office, item.Note = old.Office, old.Note
		return nil
	}
	officeSlots <- struct{}{}
	defer func() { <-officeSlots }()
	f, err := im.Inbox.Open(res.Path)
	if err != nil {
		return err
	}
	defer f.Close()
	lines, textErr := officetext.Extract(f, item.Size, item.Format)
	if err := im.VerifySource(res.Source, f); err != nil {
		return err
	}
	item.Office = &readerIndex{Entries: len(lines)}
	if textErr != nil {
		item.Note = c.options.Lang.Text("No se pudo indexar todo el documento. Abre el original.", "Could not index the entire document. Open the original.")
	} else if len(lines) == 0 {
		item.Note = c.options.Lang.Text("No se encontró texto para buscar.", "No searchable text found.")
	}
	if len(lines) == 0 {
		return nil
	}
	item.SearchFilter = searchFilter(lines)
	data, err := encodeLines(lines)
	if err != nil {
		return err
	}
	path := "office-text/" + item.Hash + ".js"
	var previous string
	if a := old.textIndex(); a != nil && a.Path == path {
		previous = a.Digest
	}
	a, err := c.write(path, data, previous)
	item.Office.Text = &a
	return err
}

func (l Language) textReport(item catalogItem) string {
	note := item.Note
	switch {
	case item.Format == "pdf":
		note += fmt.Sprintf(l.Text(" Páginas con texto para buscar %d/%d.", " Searchable pages %d/%d."), item.IndexedPages, item.Pages)
	case item.EPUB != nil && item.EPUB.Entries > 0:
		note += fmt.Sprintf(l.Text(" Párrafos con texto %d.", " Searchable paragraphs %d."), item.EPUB.Entries)
	case item.Office != nil && item.Office.Entries > 0:
		label := l.Text(" Celdas con texto %d.", " Searchable cells %d.")
		if item.Format == "docx" {
			label = l.Text(" Párrafos con texto %d.", " Searchable paragraphs %d.")
		}
		note += fmt.Sprintf(label, item.Office.Entries)
	}
	return strings.TrimSpace(note)
}
