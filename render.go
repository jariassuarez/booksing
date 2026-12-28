package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"path/filepath"
	"strings"

	"github.com/jariassuarez/booksing/v12/comic"
	"github.com/jariassuarez/booksing/v12/epub"
	"github.com/jariassuarez/booksing/v12/internal/media"
)

//go:embed templates/*.html
var layouts embed.FS

const defaultLibraryName = "Booksing"

func pageTemplates(lang uiLanguage, name string) *template.Template {
	funcs := template.FuncMap{"tr": lang.text, "authorName": lang.authorName, "authorPath": authorPath,
		"breadcrumbs": lang.breadcrumbs,
		"folderJSON": func(folders []string) (string, error) {
			data, err := json.Marshal(folders)
			return string(data), err
		},
		"libraryName": func() string { return name }}
	return template.Must(template.New("library").Funcs(funcs).ParseFS(layouts, "templates/*.html"))
}

type folderLink struct{ Name, Path string }

func (l uiLanguage) breadcrumbs(folder string) []folderLink {
	if folder == "." {
		return []folderLink{{l.text("Carpeta raíz", "Root folder"), "."}}
	}
	var links []folderLink
	var path string
	for _, name := range strings.Split(folder, "/") {
		path += name
		links = append(links, folderLink{name, path})
		path += "/"
	}
	return links
}

func (c *catalog) html(path, layout string, value any, previous string) (artifact, error) {
	var buf bytes.Buffer
	if err := c.pages.ExecuteTemplate(&buf, layout, value); err != nil {
		return artifact{}, err
	}
	return c.write(path, buf.Bytes(), previous)
}

type detailPage struct {
	catalogItem
	Original template.URL
	Text     string
}

func (c *catalog) renderItem(res *catalogJob, im *importer) (catalogItem, error) {
	item := catalogItem{Book: res.book, Folders: res.folders}
	item.Path = res.path
	if item.Format == "pdf" && !item.HasCover {
		item.Note = c.options.lang.text("No se pudo generar la portada. Puedes abrir el PDF.", "Cover unavailable. You can still open the PDF.")
	}
	if item.HasCover {
		item.CoverPath = res.record.Cover
		if res.cached {
			item.CoverDigest = c.old.Books[item.Hash].CoverDigest
		} else {
			var err error
			item.CoverDigest, err = fileDigest(c.root, item.CoverPath)
			if err != nil {
				return item, err
			}
		}
	}
	var text string
	if c.pdfMode != "" && item.Format == "pdf" {
		if err := c.indexPDF(&item, res.outcome, im); err != nil {
			return item, err
		}
	}
	if c.options.readers && item.Format != "pdf" {
		file, err := im.inbox.Open(res.path)
		if err != nil {
			return item, err
		}
		defer file.Close()
		if item.Format == "epub" {
			text, err = epub.Text(file, item.Size)
			if err != nil {
				item.Note = c.options.lang.text("No hay vista previa. Abre el EPUB original.", "Text preview unavailable. Open the original EPUB.")
			}
		} else {
			archive, err := comic.Open(file, item.Size, item.Format)
			if err != nil {
				return item, err
			}
			for n := 1; n <= archive.Pages(); n++ {
				data, err := archive.Page(n)
				if err != nil {
					item.Note = fmt.Sprintf(c.options.lang.text("No se pudo leer la página %d. Abre el cómic original.", "Page %d could not be decoded. Open the original comic."), n)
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
		if err := im.verifySource(res.source, file); err != nil {
			return item, err
		}
	}
	link := originalURL(filepath.Join(im.cfg.ImportDir, res.path))
	detail, err := c.html("pages/"+item.Hash+".html", "detail", detailPage{item, link, text}, c.old.Books[item.Hash].Detail.Digest)
	item.Detail = detail
	return item, err
}

// Render each distinct new book once. Workers own separate output paths and
// the collector alone updates the manifest.
func (c *catalog) renderPages(jobs map[string]*catalogJob, im *importer, books map[string]catalogItem) error {
	if len(jobs) == 0 {
		return nil
	}
	type result struct {
		item catalogItem
		err  error
	}
	input := make(chan *catalogJob)
	output := make(chan result)
	for range min(len(jobs), im.cfg.Workers) {
		go func() {
			for res := range input {
				item, err := c.renderItem(res, im)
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
