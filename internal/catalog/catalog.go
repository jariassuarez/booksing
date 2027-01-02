package catalog

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
	"github.com/jariassuarez/booksing/v12/internal/storage"
)

const catalogManifest = ".booksing-catalog.json"
const catalogVersion = 2

type artifact struct {
	Path   string
	Digest string
}

type catalogItem struct {
	importer.Book
	FirstSeen    int64
	Navigation   seriesLinks   `json:",omitzero"`
	Base         *sourceFields `json:",omitempty"`
	EPUB         *readerIndex  `json:",omitempty"`
	Folders      []string
	Detail       artifact
	CoverDigest  string
	Images       []artifact   `json:",omitempty"`
	Note         string       `json:",omitempty"`
	PDFText      *artifact    `json:",omitempty"`
	SearchFilter string       `json:",omitempty"`
	IndexedPages int          `json:",omitempty"`
	Office       *readerIndex `json:",omitempty"`
}

// A single item may be present in several source folders. Keep the primary
// original independent of the order in which the scan workers finish.
type catalogJob struct {
	importer.Outcome
	folders []string
}

type catalogState struct {
	Version                 int
	Source, Policy          string
	Settings                *scanSettings `json:",omitempty"`
	PageSignature           string
	Obsolete                map[string]string `json:",omitempty"`
	LibraryName             string
	PDFMode                 string
	TextSearch              artifact `json:"PDFSearch"`
	Files                   map[string]importer.Receipt
	Books                   map[string]catalogItem
	Index, Report, Authors  artifact
	FolderDirectory         artifact
	SeriesDirectory, Manage artifact
	LinkBase                string
	Language                Language
	EPUBSearch              bool
	Edits                   map[string]bookEdit     `json:",omitempty"`
	Aliases                 map[string]string       `json:",omitempty"`
	Retired                 map[string]retiredBook  `json:",omitempty"`
	Assets                  []artifact              `json:",omitempty"`
	AuthorPages             map[string]authorRecord `json:",omitempty"`
}

type catalog struct {
	root          *os.Root
	options       Options
	out           io.Writer
	old           catalogState
	recheck       map[string]bool
	pages         *template.Template
	pdfMode       string
	ocr           pdfcover.OCR
	beforePublish func() error
	pendingMu     sync.Mutex
	pending       []pendingFile
}

type fileResult struct{ Name, Status, Reason string }

func (c *catalog) load(input string) error {
	data, err := c.root.ReadFile(catalogManifest)
	if errors.Is(err, fs.ErrNotExist) && !c.options.Audit && !c.options.Repair && c.options.retry == "" && !c.options.RetryRejected && !c.options.Relocate && c.options.Apply == "" {
		entries, err := fs.ReadDir(c.root.FS(), ".")
		if err != nil {
			return err
		}
		if len(entries) != 0 {
			return errors.New(c.options.Lang.Text("Elige una carpeta de salida vacía o una biblioteca creada con Booksing.", "Choose an empty output folder or an existing Booksing catalog."))
		}
		c.old = catalogState{Version: catalogVersion, Source: input}
		return c.save(c.old)
	}
	if err != nil {
		return err
	}
	if err := c.decodeManifest(data); err != nil {
		return err
	}
	if c.old.Source != input && !c.options.Relocate {
		return fmt.Errorf(c.options.Lang.Text("Esta biblioteca corresponde a %q. Elige otra carpeta de salida.", "This catalog belongs to %q. Choose another output folder."), c.old.Source)
	}
	if name := c.options.retry; name != "" {
		if _, ok := c.old.Files[name]; !ok {
			return fmt.Errorf("unknown source %q", name)
		}
	}
	return nil
}

func (c *catalog) decodeManifest(data []byte) error {
	if !storage.Regular(c.root, catalogManifest, -1) || json.Unmarshal(data, &c.old) != nil || (c.old.Version != 1 && c.old.Version != catalogVersion) {
		return errors.New(c.options.Lang.Text("No se reconoce el catálogo. Elige otra carpeta de salida.", "Unrecognized catalog. Choose another output folder."))
	}
	return nil
}

func (c *catalog) save(state catalogState) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	tmp, digest, err := storage.Stage(c.root, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	defer c.root.Remove(tmp)
	if _, err := c.root.Lstat(catalogManifest); errors.Is(err, fs.ErrNotExist) {
		return storage.Publish(c.root, tmp, catalogManifest, digest)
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
		if filepath.Ext(path) != ".html" && filepath.Dir(path) != "assets" {
			return a, storage.Store(c.root, path, bytes.NewReader(data), int64(len(data)))
		}
		return a, c.queueFile(path, data, true)
	}
	if err != nil {
		return a, err
	}
	if current != previous || previous == "" {
		edits, ok := c.pageEdits(path, previous)
		if !ok {
			return a, fmt.Errorf(c.options.Lang.Text("Se ha modificado %q. Usa Reparar para conservar una copia y regenerar el archivo.", "Output %q was modified. Use Repair to keep a copy and regenerate the file."), path)
		}
		if c.old.LibraryName == c.options.LibraryName {
			if previous == a.Digest {
				return a, nil
			}
			data = edits.apply(data)
		}
	}
	return a, c.queueFile(path, data, false)
}

// A cancel request can discard staged pages without changing the last
// published library. New content-addressed media may be reused on retry.
type pendingFile struct {
	tmp, path, digest string
	create            bool
}

func (c *catalog) queueFile(path string, data []byte, create bool) error {
	if err := c.options.canceled(); err != nil {
		return err
	}
	tmp, digest, err := storage.Stage(c.root, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	c.pendingMu.Lock()
	c.pending = append(c.pending, pendingFile{tmp, path, digest, create})
	c.pendingMu.Unlock()
	return nil
}

func (c *catalog) discardPending() {
	for _, p := range c.pending {
		if p.tmp != "" {
			c.root.Remove(p.tmp)
		}
	}
}

func (c *catalog) commit(next catalogState) error {
	if err := c.options.canceled(); err != nil {
		return err
	}
	c.publicationProgress(0)
	if c.beforePublish != nil {
		if err := c.beforePublish(); err != nil {
			return err
		}
	}
	for i, p := range c.pending {
		if p.create {
			if err := storage.Publish(c.root, p.tmp, p.path, p.digest); err != nil {
				return err
			}
		} else {
			if err := c.root.Rename(p.tmp, p.path); err != nil {
				return err
			}
			c.pending[i].tmp = ""
		}
		c.publicationProgress(i + 1)
	}
	if err := c.save(next); err != nil {
		return err
	}
	c.publicationProgress(len(c.pending) + 1)
	return nil
}

func (c *catalog) build(im *importer.Scanner) error {
	policy := fmt.Sprintf("%d %q %t %s", im.Config.MaxSize, im.Config.AcceptedLanguages, c.options.ComicPages, c.options.Lang.Text("es", "en"))
	next := catalogState{Version: catalogVersion, Source: im.Config.ImportDir, Policy: policy, LibraryName: c.options.LibraryName, PDFMode: c.pdfMode,
		Edits: c.old.Edits, Aliases: c.old.Aliases, EPUBSearch: c.options.EPUBText, Language: c.options.Lang,
		Files: map[string]importer.Receipt{}, Books: map[string]catalogItem{}}
	next.Settings = &scanSettings{MaxSize: im.Config.MaxSize, Languages: im.Config.AcceptedLanguages, Excluded: c.options.Exclude, Comics: c.options.ComicPages}
	prior, settingsErr := c.old.settings()
	// Version 1 receipts refer to managed copies. Rebuild links from the
	// input tree and leave the old books and rejected files untouched.
	if c.old.Version == catalogVersion && settingsErr == nil && prior.MaxSize == im.Config.MaxSize && slices.Equal(prior.Languages, im.Config.AcceptedLanguages) {
		reusable := make(map[string]importer.Receipt, len(c.old.Files))
		// Duplicates share all output artifacts, including the thumbnail.
		present := make(map[string]bool, len(c.old.Books))
		for name, rec := range c.old.Files {
			if err := c.options.canceled(); err != nil {
				return err
			}
			if c.options.RetryRejected && rec.Failed != "" || name == c.options.retry || rec.Hash != "" && rec.Hash == c.old.Files[c.options.retry].Hash || c.recheck[name] || c.recheck[rec.Hash] {
				continue
			}
			if rec.Hash != "" {
				valid, checked := present[rec.Hash]
				if !checked {
					item, ok := c.old.Books[rec.Hash]
					item.restoreSource()
					index := item.textIndex()
					valid = ok &&
						(!officeFormat(item.Format) || item.Office != nil) &&
						(index == nil || storage.Regular(c.root, index.Path, -1)) &&
						(!item.HasCover || storage.Regular(c.root, item.CoverPath, -1))
					present[rec.Hash] = valid
				}
				if !valid {
					continue
				}
			}
			reusable[name] = rec
		}
		im.Reuse(reusable)
	}
	jobs := make(map[string]*catalogJob)
	var failures, cached int
	var firstError error
	for res := range im.Scan() {
		if res.Err != nil {
			if firstError == nil {
				firstError = fmt.Errorf("%s · %w", res.Path, res.Err)
			}
			failures++
			fmt.Fprintf(c.out, "Error  %s  %v\n", res.Path, res.Err)
			continue
		}
		next.Files[res.Path] = res.Record
		if hash := res.Record.Hash; hash != "" {
			// Pick the same original as the report, including cached duplicates.
			job := jobs[hash]
			if job == nil {
				job = &catalogJob{Outcome: res}
				jobs[hash] = job
			} else if preferred := next.Edits[hash].Preferred; res.Path == preferred || job.Path != preferred && res.Path < job.Path {
				job.Outcome = res
			}
			job.folders = append(job.folders, filepath.ToSlash(filepath.Dir(res.Path)))
		}
		if c.options.Notify != nil {
			c.options.report("Archivos revisados", "Files checked", len(next.Files), 0, filepath.Base(res.Path))
		}
		if res.Cached {
			cached++
			continue
		}
		status := "Linked"
		if res.Record.Failed != "" {
			status = "Rejected"
		} else if res.Record.Hash == "" {
			status = "Filtered"
		}
		fmt.Fprintf(c.out, "[%d] %s  %s  %s\n", len(next.Files), status, res.Path, res.Record.Reason)
	}
	if err := c.options.canceled(); err != nil {
		return err
	}
	if failures != 0 {
		return fmt.Errorf(c.options.Lang.Text("Errores de importación (%d). Revisa %w", "Import errors (%d). Check %w"), failures, firstError)
	}
	for hash, res := range jobs {
		slices.Sort(res.folders)
		res.folders = slices.Compact(res.folders)
		if !res.Cached {
			continue
		}
		old := c.old.Books[hash]
		old.restoreSource()
		if (old.Format != "epub" || (old.EPUB != nil) == c.options.EPUBText) &&
			(old.Format != "pdf" || c.old.PDFMode == next.PDFMode) &&
			(old.Format != "cbz" && old.Format != "cbr" || prior.Comics == c.options.ComicPages) &&
			(old.Note == "" || c.old.Language == next.Language) {
			if index := old.textIndex(); index != nil && old.SearchFilter == "" {
				if err := c.options.canceled(); err != nil {
					return err
				}
				c.options.report("Actualizando búsqueda", "Updating search", 0, 0, old.Title)
				old.SearchFilter = c.cachedFilter(*index)
			}
			old.Path, old.Folders = res.Path, res.folders
			next.Books[hash] = old
			delete(jobs, hash)
		} else {
			res.Book = old.Book
		}
	}
	if err := c.renderPages(jobs, im, next.Books); err != nil {
		return err
	}
	return c.finish(&next, cached)
}

func fileDigest(root *os.Root, path string) (string, error) {
	return digestContext(nil, root, path)
}

func digestContext(ctx context.Context, root *os.Root, path string) (string, error) {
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
	if _, err := io.Copy(digest, storage.ScanReader{Context: ctx, Reader: file}); err != nil {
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
	total, done := c.old.originalCount(), 0
	for name, rec := range c.old.Files {
		if c.options.canceled() != nil {
			return problems, first
		}
		if rec.Hash == "" {
			continue
		}
		digest, err := digestContext(c.options.Context, inbox, name)
		done++
		c.options.report("Verificando originales", "Checking originals", done, total, name)
		if err != nil || digest != rec.Hash {
			fmt.Fprintln(c.out, c.options.Lang.Text("Original ausente o modificado:", "Source missing or changed:"), name)
			c.recheck[name] = true
			issue(name)
		} else {
			verified[rec.Hash] = name
		}
	}
	check := func(a artifact, hash string) {
		if c.options.canceled() != nil {
			return
		}
		digest, err := digestContext(c.options.Context, c.root, a.Path)
		if c.options.canceled() != nil {
			return
		}
		done++
		c.options.report("Verificando catálogo", "Checking catalog", done, total, a.Path)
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
			fmt.Fprintln(c.out, c.options.Lang.Text("Falta:", "Missing:"), a.Path)
		} else {
			fmt.Fprintln(c.out, c.options.Lang.Text("Modificado o ilegible:", "Changed or unreadable:"), a.Path)
		}
		if !c.options.Repair {
			return
		}
		if hash != "" && verified[hash] == "" {
			return
		}
		if hash != "" && a.Path != c.old.Books[hash].Detail.Path {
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
	done, total = 0, 0
	if c.options.Notify != nil {
		c.old.artifacts(func(artifact, string) { total++ })
	}
	c.old.artifacts(check)
	fmt.Fprintf(c.out, "Audit checked %d books, %d issue(s).\n", len(c.old.Books), problems)
	return problems, first
}

// Enumerate all live outputs, including original covers hidden by corrections.
func (s catalogState) artifacts(check func(artifact, string)) {
	check(s.Index, "")
	check(s.Report, "")
	for _, asset := range s.Assets {
		check(asset, "")
	}
	if s.TextSearch.Path != "" {
		check(s.TextSearch, "")
	}
	if s.Authors.Path != "" {
		check(s.Authors, "")
	}
	if s.FolderDirectory.Path != "" {
		check(s.FolderDirectory, "")
	}
	for _, a := range []artifact{s.SeriesDirectory, s.Manage} {
		if a.Path != "" {
			check(a, "")
		}
	}
	for path, page := range s.AuthorPages {
		if page.Signature != "" {
			check(artifact{path, page.Digest}, "")
		}
	}
	for hash, item := range s.Books {
		check(item.Detail, hash)
		if item.Base != nil && item.Base.CoverPath != "" && item.Base.CoverPath != item.CoverPath {
			check(artifact{item.Base.CoverPath, item.Base.CoverDigest}, hash)
		}
		if index := item.textIndex(); index != nil {
			check(*index, hash)
		}
		if item.CoverPath != "" {
			check(artifact{item.CoverPath, item.CoverDigest}, hash)
		}
		for _, a := range item.Images {
			check(a, hash)
		}
	}
}
