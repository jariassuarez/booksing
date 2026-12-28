package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
)

const catalogManifest = ".booksing-catalog.json"
const catalogVersion = 2

type artifact struct {
	Path   string
	Digest string
}

type catalogItem struct {
	Book
	Folders      []string
	Detail       artifact
	CoverDigest  string
	Images       []artifact `json:",omitempty"`
	Note         string     `json:",omitempty"`
	PDFText      *artifact  `json:",omitempty"`
	IndexedPages int        `json:",omitempty"`
}

// A single item may be present in several source folders. Keep the primary
// original independent of the order in which the scan workers finish.
type catalogJob struct {
	outcome
	folders []string
}

type catalogState struct {
	Version                int
	Source, Policy         string
	LibraryName            string
	PDFMode                string
	PDFSearch              artifact
	Files                  map[string]receipt
	Books                  map[string]catalogItem
	Index, Report, Authors artifact
	FolderDirectory        artifact
	Assets                 []artifact              `json:",omitempty"`
	AuthorPages            map[string]authorRecord `json:",omitempty"`
}

type catalog struct {
	root    *os.Root
	options options
	out     io.Writer
	old     catalogState
	recheck map[string]bool
	pages   *template.Template
	pdfMode string
	ocr     pdfcover.OCR
}

type fileResult struct{ Name, Status, Reason string }

func (c *catalog) load(input string) error {
	data, err := c.root.ReadFile(catalogManifest)
	if errors.Is(err, fs.ErrNotExist) && !c.options.audit && !c.options.repair && c.options.retry == "" {
		entries, err := fs.ReadDir(c.root.FS(), ".")
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			return errors.New(c.options.lang.text("Elige una carpeta de salida vacía o una biblioteca creada con Booksing.", "Choose an empty output folder or an existing Booksing catalog."))
		}
		c.old = catalogState{Version: catalogVersion, Source: input}
		return c.save(c.old)
	}
	if err != nil {
		return err
	}
	if !regular(c.root, catalogManifest, -1) || json.Unmarshal(data, &c.old) != nil || (c.old.Version != 1 && c.old.Version != catalogVersion) {
		return errors.New(c.options.lang.text("No se reconoce el catálogo. Elige otra carpeta de salida.", "Unrecognized catalog. Choose another output folder."))
	}
	if c.old.Source != input {
		return fmt.Errorf(c.options.lang.text("Esta biblioteca corresponde a %q. Elige otra carpeta de salida.", "This catalog belongs to %q. Choose another output folder."), c.old.Source)
	}
	if name := c.options.retry; name != "" {
		if _, ok := c.old.Files[name]; !ok {
			return fmt.Errorf("unknown source %q", name)
		}
	}
	return nil
}

func (c *catalog) save(state catalogState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tmp, digest, err := stage(c.root, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	defer c.root.Remove(tmp)
	if _, err := c.root.Lstat(catalogManifest); errors.Is(err, fs.ErrNotExist) {
		return publish(c.root, tmp, catalogManifest, digest)
	}
	return c.root.Rename(tmp, catalogManifest)
}

// write publishes a complete generated file. Keep plain title and header
// edits unless the library is renamed. All other changes require repair.
func (c *catalog) write(path string, data []byte, previous string) (artifact, error) {
	a := artifact{path, fmt.Sprintf("%x", sha256.Sum256(data))}
	current, err := fileDigest(c.root, path)
	if err == nil && current == a.Digest {
		return a, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return a, store(c.root, path, bytes.NewReader(data), int64(len(data)))
	}
	if err != nil {
		return a, err
	}
	if current != previous || previous == "" {
		edits, ok := c.pageEdits(path, previous)
		if !ok {
			return a, fmt.Errorf(c.options.lang.text("Se ha modificado %q. Usa Reparar para conservar una copia y regenerar el archivo.", "Output %q was modified. Use Repair to keep a copy and regenerate the file."), path)
		}
		if c.old.LibraryName == c.options.libraryName {
			if previous == a.Digest {
				return a, nil
			}
			data = edits.apply(data)
		}
	}
	tmp, _, err := stage(c.root, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return a, err
	}
	defer c.root.Remove(tmp)
	return a, c.root.Rename(tmp, path)
}

func (c *catalog) build(im *importer) error {
	c.pages = pageTemplates(c.options.lang, c.options.libraryName)
	policy := fmt.Sprintf("%d %q %t %s", im.cfg.MaxSize, im.cfg.AcceptedLanguages, c.options.readers, c.options.lang.text("es", "en"))
	next := catalogState{Version: catalogVersion, Source: im.cfg.ImportDir, Policy: policy, LibraryName: c.options.libraryName, PDFMode: c.pdfMode,
		Files: map[string]receipt{}, Books: map[string]catalogItem{}}
	// Version 1 receipts refer to managed copies. Rebuild links from the
	// input tree and leave the old books and rejected files untouched.
	if c.old.Version == catalogVersion && c.old.Policy == policy {
		im.state.Files = make(map[string]receipt, len(c.old.Files))
		// Duplicates share all output artifacts, including the thumbnail.
		present := make(map[string]bool, len(c.old.Books))
		for name, rec := range c.old.Files {
			if name == c.options.retry || rec.Hash != "" && rec.Hash == c.old.Files[c.options.retry].Hash || c.recheck[name] || c.recheck[rec.Hash] {
				continue
			}
			if rec.Hash != "" {
				valid, checked := present[rec.Hash]
				if !checked {
					item, ok := c.old.Books[rec.Hash]
					valid = ok && regular(c.root, item.Detail.Path, -1) &&
						(item.PDFText == nil || regular(c.root, item.PDFText.Path, -1)) &&
						(!item.HasCover || regular(c.root, item.CoverPath, -1))
					present[rec.Hash] = valid
				}
				if !valid {
					continue
				}
			}
			im.state.Files[name] = rec
		}
	}
	jobs := make(map[string]*catalogJob)
	var failures, cached int
	var firstError error
	for res := range im.scan() {
		if res.err != nil {
			if firstError == nil {
				firstError = fmt.Errorf("%s · %w", res.path, res.err)
			}
			failures++
			fmt.Fprintf(c.out, "Error  %s  %v\n", res.path, res.err)
			continue
		}
		next.Files[res.path] = res.record
		if hash := res.record.Hash; hash != "" {
			// Pick the same original as the report, including cached duplicates.
			job := jobs[hash]
			if job == nil {
				job = &catalogJob{outcome: res}
				jobs[hash] = job
			} else if res.path < job.path {
				job.outcome = res
			}
			job.folders = append(job.folders, filepath.ToSlash(filepath.Dir(res.path)))
		}
		if c.options.notify != nil {
			c.options.update(progress{current: len(next.Files), label: filepath.Base(res.path)})
		}
		if res.cached {
			cached++
			continue
		}
		status := "Linked"
		if res.record.Failed != "" {
			status = "Rejected"
		} else if res.record.Hash == "" {
			status = "Filtered"
		}
		fmt.Fprintf(c.out, "[%d] %s  %s  %s\n", len(next.Files), status, res.path, res.record.Reason)
	}
	if failures != 0 {
		return fmt.Errorf(c.options.lang.text("Errores de importación (%d). Revisa %w", "Import errors (%d). Check %w"), failures, firstError)
	}
	for hash, res := range jobs {
		slices.Sort(res.folders)
		res.folders = slices.Compact(res.folders)
		if !res.cached {
			continue
		}
		old := c.old.Books[hash]
		// Rewrite legacy inline pages once to point at the shared assets.
		if len(c.old.Assets) > 0 && old.Path == res.path && slices.Equal(old.Folders, res.folders) && c.old.LibraryName == next.LibraryName &&
			(old.Format != "pdf" || c.old.PDFMode == next.PDFMode) {
			next.Books[hash] = old
			delete(jobs, hash)
		} else {
			res.book = old.Book
		}
	}
	if err := c.renderAssets(&next); err != nil {
		return err
	}
	if err := c.renderPages(jobs, im, next.Books); err != nil {
		return err
	}
	names := make([]string, 0, len(next.Files))
	for name, rec := range next.Files {
		if item := next.Books[rec.Hash]; item.Format == "pdf" {
			rec.Cover, rec.Reason = item.CoverPath, ""
			if !item.HasCover {
				rec.Reason = "PDF cover unavailable"
			}
			next.Files[name] = rec
		}
		names = append(names, name)
	}
	slices.Sort(names)
	report := make([]fileResult, 0, len(names))
	primary := map[string]bool{}
	for _, name := range names {
		rec := next.Files[name]
		row := fileResult{Name: name, Reason: rec.Reason}
		switch {
		case rec.Failed != "":
			row.Status = c.options.lang.text("Rechazado", "Rejected")
		case rec.Hash == "":
			row.Status = c.options.lang.text("Excluido", "Filtered")
		case primary[rec.Hash]:
			row.Status = c.options.lang.text("Duplicado", "Duplicate")
		default:
			primary[rec.Hash] = true
			item := next.Books[rec.Hash]
			row.Status, row.Reason = c.options.lang.text("Indexado", "Indexed"), item.Note
			if item.Format == "pdf" && c.pdfMode != "" {
				row.Reason += fmt.Sprintf(c.options.lang.text(" Páginas con texto para buscar %d/%d.", " Searchable pages %d/%d."), item.IndexedPages, item.Pages)
			}
		}
		report = append(report, row)
	}
	var err error
	next.Report, err = c.html("report.html", "report", report, c.old.Report.Digest)
	if err != nil {
		return err
	}
	if err := c.renderShelves(&next); err != nil {
		return err
	}
	if c.old.Version != next.Version || c.old.LibraryName != next.LibraryName || c.old.Policy != policy || !slices.Equal(c.old.Assets, next.Assets) ||
		c.old.PDFMode != next.PDFMode || c.old.PDFSearch != next.PDFSearch || c.old.FolderDirectory != next.FolderDirectory ||
		len(jobs) != 0 || cached != len(report) || len(report) != len(c.old.Files) || next.Index != c.old.Index ||
		next.Report != c.old.Report || next.Authors != c.old.Authors || !maps.Equal(next.AuthorPages, c.old.AuthorPages) {
		if err := c.save(next); err != nil {
			return err
		}
	}
	if c.options.notify != nil {
		c.options.update(progress{summary: fmt.Sprintf(c.options.lang.text("Libros %d · Archivos revisados %d · Reutilizados %d", "Books %d · Files checked %d · Reused %d"), len(next.Books), len(report), cached)})
	}
	fmt.Fprintf(c.out, "%d books • %d files checked • %d reused. See report.html for individual results.\n", len(next.Books), len(report), cached)
	return nil
}

func fileDigest(root *os.Root, path string) (string, error) {
	info, err := root.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("expected a regular file at %q", path)
	}
	file, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

// The default audit is read-only. Repair can set aside a damaged generated
// file only when another verified source is available.
func (c *catalog) audit(inbox *os.Root) (int, string) {
	c.recheck = make(map[string]bool)
	problems := 0
	var first string
	issue := func(path string) {
		if problems == 0 {
			first = path
		}
		problems++
	}
	verified := make(map[string]string)
	for name, rec := range c.old.Files {
		if rec.Hash == "" {
			continue
		}
		digest, err := fileDigest(inbox, name)
		if err != nil || digest != rec.Hash {
			fmt.Fprintln(c.out, "Source missing or changed:", name)
			c.recheck[name] = true
			issue(name)
		} else {
			verified[rec.Hash] = name
		}
	}
	check := func(a artifact, hash string) {
		digest, err := fileDigest(c.root, a.Path)
		if err == nil {
			if digest == a.Digest {
				return
			}
			if _, ok := c.pageEdits(a.Path, a.Digest); ok {
				return
			}
		}
		issue(a.Path)
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintln(c.out, "Missing:", a.Path)
		} else {
			fmt.Fprintln(c.out, "Changed or unreadable:", a.Path)
		}
		if !c.options.repair {
			return
		}
		if hash != "" && verified[hash] == "" {
			return
		}
		if hash != "" {
			c.recheck[hash] = true
		}
		if err != nil {
			return
		}
		dir := "preserved-" + rand.Text()
		dest := filepath.Join(dir, filepath.Base(a.Path))
		if err := c.root.Mkdir(dir, 0700); err != nil {
			fmt.Fprintln(c.out, err)
			return
		}
		if err := c.root.Rename(a.Path, dest); err != nil {
			fmt.Fprintln(c.out, err)
			return
		}
		fmt.Fprintln(c.out, "Preserved modified output at", dest)
	}
	check(c.old.Index, "")
	check(c.old.Report, "")
	for _, asset := range c.old.Assets {
		check(asset, "")
	}
	if c.old.PDFSearch.Path != "" {
		check(c.old.PDFSearch, "")
	}
	if c.old.Authors.Path != "" {
		check(c.old.Authors, "")
	}
	if c.old.FolderDirectory.Path != "" {
		check(c.old.FolderDirectory, "")
	}
	for path, page := range c.old.AuthorPages {
		if page.Signature != "" {
			check(artifact{path, page.Digest}, "")
		}
	}
	for hash, item := range c.old.Books {
		check(item.Detail, hash)
		if item.PDFText != nil {
			check(*item.PDFText, hash)
		}
		if item.CoverPath != "" {
			check(artifact{item.CoverPath, item.CoverDigest}, hash)
		}
		for _, a := range item.Images {
			check(a, hash)
		}
	}
	fmt.Fprintf(c.out, "Audit checked %d books, %d issue(s).\n", len(c.old.Books), problems)
	return problems, first
}
