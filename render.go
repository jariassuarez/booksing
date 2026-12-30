package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"strings"

	"github.com/jariassuarez/booksing/v12/comic"
	"github.com/jariassuarez/booksing/v12/epub"
	"github.com/jariassuarez/booksing/v12/internal/media"
)

//go:embed templates/*.html templates/catalog.css templates/booksing.js
var layouts embed.FS

const defaultLibraryName = "Booksing"

func pageTemplates(lang uiLanguage, name string) *template.Template {
	funcs := template.FuncMap{"tr": lang.text, "authorName": lang.authorName, "authorPath": authorPath,
		"header": func(title, prefix string) any {
			return struct{ Title, Prefix string }{title, prefix}
		},
		"breadcrumbs": lang.breadcrumbs,
		"folderJSON": func(folders []string) (string, error) {
			data, err := json.Marshal(folders)
			return string(data), err
		},
		"libraryName": func() string { return name }}
	return template.Must(template.New("library").Funcs(funcs).ParseFS(layouts, "templates/*.html"))
}

// Shared files are owned and audited just like the generated pages. Never
// replace an unrelated file in an existing output directory.
func (c *catalog) renderAssets(next *catalogState) error {
	for _, file := range []string{"catalog.css", "booksing.js"} {
		data, err := layouts.ReadFile("templates/" + file)
		if err != nil {
			return err
		}
		path := "assets/" + file
		var before string
		for _, old := range c.old.Assets {
			if old.Path == path {
				before = old.Digest
			}
		}
		a, err := c.write(path, data, before)
		if err != nil {
			return err
		}
		next.Assets = append(next.Assets, a)
	}
	return nil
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
}

func (c *catalog) renderItem(res *catalogJob, im *importer) (catalogItem, error) {
	item := catalogItem{Book: res.book, Folders: res.folders}
	item.Path = res.path
	if item.Format == "pdf" {
		if err := c.renderPDF(&item, res.outcome, im); err != nil {
			return item, err
		}
	} else if item.HasCover {
		item.CoverPath = res.record.Cover
		if res.cached {
			old := c.old.Books[item.Hash]
			old.restoreSource()
			item.CoverDigest = old.CoverDigest
		} else {
			var err error
			item.CoverDigest, err = fileDigest(c.root, item.CoverPath)
			if err != nil {
				return item, err
			}
		}
	}
	if officeFormat(item.Format) {
		if err := c.renderOffice(&item, res.outcome, im); err != nil {
			return item, err
		}
	}
	if c.options.epubText && item.Format == "epub" || c.options.comicPages && (item.Format == "cbz" || item.Format == "cbr") {
		file, err := im.inbox.Open(res.path)
		if err != nil {
			return item, err
		}
		defer file.Close()
		if item.Format == "epub" {
			lines, err := epub.Paragraphs(file, item.Size)
			item.EPUB = &readerIndex{Entries: len(lines)}
			if err != nil {
				item.Note = c.options.lang.text("No hay vista previa. Abre el EPUB original.", "Text preview unavailable. Open the original EPUB.")
			} else {
				item.SearchFilter = searchFilter(lines)
				data, err := encodeLines(lines)
				if err != nil {
					return item, err
				}
				index, err := c.write("epub-text/"+item.Hash+".js", data, "")
				if err != nil {
					return item, err
				}
				item.EPUB.Text = &index
			}
		} else {
			archive, err := comic.Open(file, item.Size, item.Format)
			if err != nil {
				return item, err
			}
			for n := 1; n <= archive.Pages(); n++ {
				if err := c.options.canceled(); err != nil {
					return item, err
				}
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
	return item, nil
}

// Render each distinct new book once. Workers own separate output paths and
// the collector alone updates the manifest.
func (c *catalog) renderPages(jobs map[string]*catalogJob, im *importer, books map[string]catalogItem) error {
	if len(jobs) == 0 {
		return nil
	}
	c.options.report("Portadas e índices", "Covers and indexes", 0, len(jobs), "")
	type result struct {
		item catalogItem
		err  error
	}
	input := make(chan *catalogJob)
	output := make(chan result)
	// Route PDF worker events through the collector so that progress and
	// regular CLI output always share the same writer on one goroutine.
	observer := c.options
	var events chan progress
	if observer.notify != nil {
		events = make(chan progress)
		c.options.notify = func(p progress) { events <- p }
		defer func() { c.options.notify = observer.notify }()
	}
	for range min(len(jobs), im.cfg.Workers) {
		go func() {
			for res := range input {
				if err := c.options.canceled(); err != nil {
					output <- result{err: err}
					continue
				}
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
	for n := 0; n < len(jobs); {
		var r result
		select {
		case p := <-events:
			observer.update(p)
			continue
		case r = <-output:
			n++
		}
		if c.options.canceled() != nil {
			continue
		}
		if r.err != nil {
			fmt.Fprintln(c.out, "Page generation failed:", r.err)
			if firstErr == nil {
				firstErr = r.err
			}
			continue
		}
		books[r.item.Hash] = r.item
		observer.report("Portadas e índices", "Covers and indexes", n, len(jobs), r.item.Title)
		fmt.Fprintf(c.out, "Pages %d/%d  %s\n", n, len(jobs), r.item.Title)
	}
	if err := c.options.canceled(); err != nil {
		return err
	}
	return firstErr
}
