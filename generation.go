package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"
)

// Retain just enough information to recognize a returning book and safely
// replace its retired detail page. Changes to a filename do not reset its age.
type retiredBook struct {
	FirstSeen int64
	Digest    string
}

// Relocation and catalog edits deliberately reuse the current inventory.
// In particular they never silently drop OCR or change reader settings.
func (c *catalog) republish(inbox *os.Root) error {
	if c.old.Version != catalogVersion || c.old.Index.Path == "" {
		return fmt.Errorf("%s", c.options.lang.text("Genera primero la biblioteca.", "Generate the library first."))
	}
	next := c.old
	next.Files = maps.Clone(c.old.Files)
	next.Books = maps.Clone(c.old.Books)
	next.Assets = nil
	if next.Language == "" {
		next.Language = "es"
		if strings.HasSuffix(next.Policy, " en") {
			next.Language = "en"
		}
	}
	c.options.lang = next.Language
	c.options.libraryName = next.LibraryName
	if c.options.relocate {
		count, total := 0, next.originalCount()
		for path, rec := range next.Files {
			if err := c.options.canceled(); err != nil {
				return err
			}
			if rec.Hash == "" {
				continue
			}
			// Do not bind a catalog to another tree based on timestamps alone.
			before, err := inbox.Lstat(path)
			if err != nil || !before.Mode().IsRegular() {
				return fmt.Errorf(c.options.lang.text("Falta el original %q", "Missing original %q"), path)
			}
			digest, err := digestContext(c.options.ctx, inbox, path)
			if e := c.options.canceled(); e != nil {
				return e
			}
			after, statErr := inbox.Lstat(path)
			if err != nil || statErr != nil || !os.SameFile(before, after) || stamp(before) != stamp(after) || digest != rec.Hash {
				return fmt.Errorf(c.options.lang.text("No coincide el original %q", "Original does not match %q"), path)
			}
			rec.File = stamp(after)
			next.Files[path] = rec
			count++
			c.options.report("Verificando originales", "Checking originals", count, total, path)
		}
		if count == 0 {
			return fmt.Errorf("%s", c.options.lang.text("No hay originales para verificar.", "No indexed originals to verify."))
		}
		next.Source = c.options.input
	} else if c.options.remove != "" {
		next.forgetCopy(c.options.remove)
	} else if err := c.importEdits(&next); err != nil {
		return err
	}
	// A legacy preview used inline text. Only these EPUBs need conversion
	// when relocating a pre-index catalog with readers enabled.
	legacyReaders := next.LinkBase == "" && strings.HasSuffix(next.Policy, " true "+string(next.Language))
	if legacyReaders && c.options.remove != "" {
		return fmt.Errorf("%s", next.Language.text("Vuelve a generar el HTML.", "Generate the HTML again."))
	}
	if legacyReaders {
		c.options.epubText = true
		next.EPUBSearch = true
	}
	for hash, item := range next.Books {
		item.restoreSource()
		if legacyReaders && item.Format == "epub" && item.EPUB == nil {
			rec := next.Files[item.Path]
			job := catalogJob{outcome: outcome{source: source{path: item.Path, stamp: rec.File}, record: rec, book: item.Book, cached: true}, folders: item.Folders}
			converted, err := c.renderItem(&job, &importer{inbox: inbox})
			if err != nil {
				return err
			}
			item = converted
		}
		next.Books[hash] = item
	}
	return c.finish(&next, len(next.Files))
}

func (c *catalog) finish(next *catalogState, cached int) error {
	next.PageSignature = pageSignature
	c.pages = pageTemplates(c.options.lang, c.options.libraryName)
	next.LinkBase = string(originalLink(c.options.output, next.Source))
	next.Retired = maps.Clone(c.old.Retired)
	now := time.Now().UTC().UnixMilli()
	for hash, b := range c.old.Books {
		if _, ok := next.Books[hash]; !ok {
			if next.Retired == nil {
				next.Retired = map[string]retiredBook{}
			}
			next.Retired[hash] = retiredBook{b.FirstSeen, b.Detail.Digest}
		}
	}
	paths := make(map[string][]string)
	for name, rec := range next.Files {
		if rec.Hash != "" {
			paths[rec.Hash] = append(paths[rec.Hash], name)
		}
	}
	for hash, book := range next.Books {
		if err := c.options.canceled(); err != nil {
			return err
		}
		slices.Sort(paths[hash])
		if len(paths[hash]) == 0 {
			return fmt.Errorf("no original for %q", book.Title)
		}
		book.Path = paths[hash][0]
		if preferred := next.Edits[hash].Preferred; next.Files[preferred].Hash == hash {
			book.Path = preferred
		}
		book.OriginalName = filepath.Base(book.Path)
		book.FirstSeen = c.old.Books[hash].FirstSeen
		if book.FirstSeen == 0 {
			book.FirstSeen = c.old.Retired[hash].FirstSeen
		}
		if book.FirstSeen == 0 {
			book.FirstSeen = now
		}
		delete(next.Retired, hash)
		if book.Format == "pdf" {
			for _, name := range paths[hash] {
				rec := next.Files[name]
				rec.Cover, rec.Reason = book.CoverPath, ""
				if !book.HasCover {
					rec.Reason = "PDF cover unavailable"
				}
				next.Files[name] = rec
			}
		}
		if err := c.correct(&book, next); err != nil {
			return err
		}
		book.Detail = artifact{Path: "pages/" + hash + ".html"}
		book.Navigation = seriesLinks{}
		next.Books[hash] = book
	}
	if err := c.renderAssets(next); err != nil {
		return err
	}
	if err := c.renderSeries(next); err != nil {
		return err
	}
	done := 0
	for hash, item := range next.Books {
		if err := c.options.canceled(); err != nil {
			return err
		}
		old := c.old.Books[hash]
		item.Detail.Digest = old.Detail.Digest
		if old.Detail.Path == "" {
			item.Detail.Digest = c.old.Retired[hash].Digest
		}
		if next.PageSignature != c.old.PageSignature || next.Language != c.old.Language || next.LinkBase != c.old.LinkBase || next.LibraryName != c.old.LibraryName ||
			!reflect.DeepEqual(old, item) || c.recheck[hash] || !regular(c.root, item.Detail.Path, -1) {
			link := originalLink(filepath.Join(c.options.output, "pages"), filepath.Join(next.Source, item.Path))
			detail, err := c.html(item.Detail.Path, "detail", detailPage{item, link}, item.Detail.Digest)
			if err != nil {
				return err
			}
			item.Detail = detail
		}
		next.Books[hash] = item
		done++
		c.options.report("Páginas de libros", "Book pages", done, len(next.Books), item.Title)
	}
	c.options.report("Generando directorios", "Building directories", 0, 0, "")
	if err := c.renderManagement(next, paths); err != nil {
		return err
	}
	report := c.report(next)
	var err error
	next.Report, err = c.html("report.html", "report", report, c.old.Report.Digest)
	if err != nil {
		return err
	}
	if err = c.renderShelves(next); err != nil {
		return err
	}
	if err = c.options.canceled(); err != nil {
		return err
	}
	next.trackObsolete(c.old)
	if len(c.pending) > 0 || !reflect.DeepEqual(c.old, *next) {
		if err = c.commit(*next); err != nil {
			return err
		}
	}
	summary := fmt.Sprintf(c.options.lang.text("Libros %d · Archivos revisados %d · Reutilizados %d", "Books %d · Files checked %d · Reused %d"), len(next.Books), len(next.Files), cached)
	if strings.HasPrefix(next.LinkBase, "file:") {
		summary += c.options.lang.text(" · Enlaces absolutos entre unidades", " · Absolute links across drives")
	}
	c.options.update(progress{summary: summary})
	fmt.Fprintf(c.out, "%d books • %d files checked • %d reused. See report.html for individual results.\n", len(next.Books), len(next.Files), cached)
	if strings.HasPrefix(next.LinkBase, "file:") {
		fmt.Fprintln(c.out, summary)
	}
	return nil
}
