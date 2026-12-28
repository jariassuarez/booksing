package main

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"os"
	"path/filepath"

	"github.com/jariassuarez/booksing/v12/comic"
	"github.com/jariassuarez/booksing/v12/epub"
	"github.com/jariassuarez/booksing/v12/internal/media"
)

//go:embed templates/*.html
var layouts embed.FS

func pageTemplates(lang uiLanguage) *template.Template {
	funcs := template.FuncMap{"tr": lang.text, "authorName": lang.authorName, "authorPath": authorPath}
	return template.Must(template.New("library").Funcs(funcs).ParseFS(layouts, "templates/*.html"))
}

var spanishPages = pageTemplates("es")
var englishPages = pageTemplates("en")

func (c *catalog) html(path, layout string, value any, previous string) (artifact, error) {
	pages := spanishPages
	if c.options.lang == "en" {
		pages = englishPages
	}
	var buf bytes.Buffer
	if err := pages.ExecuteTemplate(&buf, layout, value); err != nil {
		return artifact{}, err
	}
	return c.write(path, buf.Bytes(), previous)
}

type detailPage struct {
	catalogItem
	Text string
}

func (c *catalog) renderItem(res outcome, library *os.Root) (catalogItem, error) {
	item := catalogItem{Book: res.book}
	item.Path = filepath.ToSlash(filepath.Join("books", res.record.Path))
	if item.Format == "pdf" && !item.HasCover {
		item.Note = c.options.lang.text("No se pudo generar la portada. Puedes abrir el PDF.", "Cover unavailable. You can still open the PDF.")
	}
	if item.HasCover {
		item.CoverPath = filepath.ToSlash(filepath.Join("books", res.record.Cover))
		var err error
		item.CoverDigest, err = fileDigest(c.root, item.CoverPath)
		if err != nil {
			return item, err
		}
	}
	var text string
	if c.options.readers && item.Format != "pdf" {
		file, err := library.Open(res.record.Path)
		if err != nil {
			return item, err
		}
		defer file.Close()
		if item.Format == "epub" {
			text, err = epub.Text(file, item.Size)
			if err != nil {
				item.Note = c.options.lang.text("No hay vista previa. Descarga el EPUB original.", "Text preview unavailable. Download the original EPUB.")
			}
		} else {
			archive, err := comic.Open(file, item.Size, item.Format)
			if err != nil {
				return item, err
			}
			for n := 1; n <= archive.Pages(); n++ {
				data, err := archive.Page(n)
				if err != nil {
					item.Note = fmt.Sprintf(c.options.lang.text("No se pudo leer la página %d. Descarga el cómic original.", "Page %d could not be decoded. Download the original comic."), n)
					break
				}
				name := fmt.Sprintf("images/%s/%05d%s", item.Hash, n, media.ImageExt(data))
				a, err := c.write(name, data, "")
				if err != nil {
					return item, err
				}
				item.Images = append(item.Images, a)
			}
		}
	}
	detail, err := c.html("pages/"+item.Hash+".html", "detail", detailPage{item, text}, c.old.Books[item.Hash].Detail.Digest)
	item.Detail = detail
	return item, err
}

// Render each distinct new book once. Workers own separate output paths and
// the collector alone updates the manifest.
func (c *catalog) renderPages(jobs map[string]outcome, im *importer, books map[string]catalogItem) error {
	if len(jobs) == 0 {
		return nil
	}
	type result struct {
		item catalogItem
		err  error
	}
	input := make(chan outcome)
	output := make(chan result)
	for range min(len(jobs), im.cfg.Workers) {
		go func() {
			for res := range input {
				item, err := c.renderItem(res, im.library)
				output <- result{item, err}
			}
		}()
	}
	go func() {
		for _, res := range jobs {
			input <- res
		}
		close(input)
	}()
	var firstErr error
	for n := 1; n <= len(jobs); n++ {
		r := <-output
		if r.err != nil {
			fmt.Fprintln(c.out, "Page generation failed:", r.err)
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		books[r.item.Hash] = r.item
		c.options.update(progress{current: n, total: len(jobs), label: r.item.Title})
		fmt.Fprintf(c.out, "Pages %d/%d  %s\n", n, len(jobs), r.item.Title)
	}
	return firstErr
}
