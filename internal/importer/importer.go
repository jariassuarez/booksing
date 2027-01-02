package importer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/media"
	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
	"github.com/jariassuarez/booksing/v12/internal/storage"
)

const batchSize = 256

// Writer confirms a batch only after the backend has accepted every book.
type Writer interface {
	AddBooks([]Book) error
}

// Scanner shares discovery and metadata extraction between linked catalogs
// and server imports. Only server imports write checkpoints.
type Scanner struct {
	Context                context.Context
	Exclude                map[string]bool
	Inventory              map[string]Receipt
	Inbox, Library, Failed *os.Root
	LinkOriginals          bool
	Config                 Config
	Zone                   *time.Location
	Writer                 Writer
	Wake                   chan struct{}
	state                  scanState
	dirty                  bool
}

// A single loop owns all scans and the checkpoint. Multiple uploads during
// one scan need only one follow-up scan.
func (im *Scanner) RefreshLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		im.Refresh()
		select {
		case <-ticker.C:
		case <-im.Wake:
		}
	}
}

func (im *Scanner) Schedule() {
	select {
	case im.Wake <- struct{}{}:
	default:
	}
}

type Source struct {
	Path  string
	Stamp storage.FileStamp
}

type Outcome struct {
	Source
	Book   Book
	Record Receipt
	Err    error
	Cached bool
}

type Stats struct {
	Indexed, Duplicates, Rejected, Skipped, Errors int
}

func (im *Scanner) Refresh() Stats {
	start := time.Now()
	stats := im.index(im.Scan())
	if stats.Indexed+stats.Duplicates+stats.Rejected+stats.Errors > 0 {
		slog.Info("import scan", "indexed", stats.Indexed, "duplicates", stats.Duplicates,
			"rejected", stats.Rejected, "skipped", stats.Skipped, "errors", stats.Errors,
			"elapsed", time.Since(start))
	}
	return stats
}

// scan is shared by the standalone generator and the optional server.
// The caller drains results before updating the source receipts.
func (im *Scanner) Scan() <-chan Outcome {
	jobs := make(chan Source, im.Config.Workers)
	results := make(chan Outcome, batchSize)
	go func() {
		defer close(jobs)
		im.discover(jobs, results)
	}()
	var workers sync.WaitGroup
	var copies copyPaths
	for i := 0; i < im.Config.Workers; i++ {
		workers.Go(func() {
			for file := range jobs {
				if im.Context != nil && im.Context.Err() != nil {
					continue
				}
				rec, book, err := im.process(file, &copies)
				results <- Outcome{Source: file, Record: rec, Book: book, Err: err}
			}
		})
	}
	go func() {
		workers.Wait()
		close(results)
	}()

	return results
}

func (im *Scanner) discover(jobs chan<- Source, results chan<- Outcome) {
	err := fs.WalkDir(im.Inbox.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if im.Context != nil && im.Context.Err() != nil {
			return fs.SkipAll
		}
		file := Source{Path: filepath.FromSlash(name)}
		if d != nil && d.IsDir() && (im.Exclude[file.Path] || strings.EqualFold(d.Name(), storage.RecoveryDir)) {
			return fs.SkipDir
		}
		if err != nil {
			results <- Outcome{Source: file, Err: err}
			return nil
		}
		if _, known := im.Inventory[file.Path]; im.Inventory != nil && !known {
			return nil
		}
		format := FormatOf(name)
		if !d.Type().IsRegular() || ContentType(format) == "" {
			return nil
		}
		// Office lock files share the original extension.
		if strings.HasPrefix(d.Name(), "~$") && (format == "docx" || strings.HasPrefix(format, "xls")) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			results <- Outcome{Source: file, Err: err}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		file.Stamp = storage.Stamp(info)
		if rec, ok := im.state.Files[file.Path]; ok && rec.File == file.Stamp && im.present(rec) {
			results <- Outcome{Source: file, Record: rec, Cached: true}
		} else {
			jobs <- file
		}
		return nil
	})
	if err != nil {
		results <- Outcome{Err: err}
	}
}

// Only the collector writes the next checkpoint. A duplicate in the same scan
// shares its batch's outcome. A failed batch leaves every source retryable.
func (im *Scanner) index(results <-chan Outcome) Stats {
	var stats Stats
	next := make(map[string]Receipt, len(im.state.Files))
	batch := make([]Book, 0, batchSize)
	seen := make(map[string]bool)
	for _, rec := range im.state.Files {
		if rec.Hash != "" && !rec.needsPDFCover() {
			seen[rec.Hash] = true
		}
	}
	flush := func() {
		if len(batch) == 0 {
			return
		}
		if err := im.Writer.AddBooks(batch); err != nil {
			slog.Error("index batch failed", "books", len(batch), "err", err)
			stats.Errors += len(batch)
		} else {
			stats.Indexed += len(batch)
			for _, b := range batch {
				seen[b.Hash] = true
			}
		}
		batch = batch[:0]
	}
	for res := range results {
		switch {
		case res.Err != nil:
			stats.Errors++
			slog.Error("import failed", "file", res.Path, "err", res.Err)
			continue
		case res.Cached:
			stats.Skipped++
		case res.Book.Hash == "":
			stats.Rejected++
		default:
			hash := res.Book.Hash
			if _, found := seen[hash]; found {
				stats.Duplicates++
			} else {
				seen[hash] = false
				batch = append(batch, res.Book)
				if len(batch) == batchSize {
					flush()
				}
			}
		}
		next[res.Path] = res.Record
	}
	flush()
	if stats.Errors > 0 {
		for path, rec := range next {
			if success, tried := seen[rec.Hash]; tried && !success {
				delete(next, path)
			}
		}
	}
	if len(next) != len(im.state.Files) || len(next) != stats.Skipped {
		im.state.Files = next
		im.dirty = true
	}
	if im.dirty {
		if err := im.saveState(); err != nil {
			slog.Error("saving scan checkpoint", "err", err)
			stats.Errors++
		} else {
			im.dirty = false
		}
	}
	return stats
}

// Untitled books take their title from the source filename. Reuse the same
// destination for other names of the same book, including after a restart.
type copyPaths struct {
	mu     sync.Mutex
	byHash map[string]string
}

func (p *copyPaths) base(book Book, previous map[string]Receipt) string {
	base := GetBookPath(book.Title, book.Author) + "-" + book.Hash
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.byHash == nil {
		p.byHash = make(map[string]string)
		for _, rec := range previous {
			stem := strings.TrimSuffix(rec.Path, filepath.Ext(rec.Path))
			if rec.Hash != "" && filepath.IsLocal(stem) && strings.HasSuffix(stem, "-"+rec.Hash) {
				p.byHash[rec.Hash] = stem
			}
		}
	}
	if existing := p.byHash[book.Hash]; existing != "" {
		return existing
	}
	p.byHash[book.Hash] = base
	return base
}

func (im *Scanner) process(file Source, copies *copyPaths) (Receipt, Book, error) {
	rec := Receipt{File: file.Stamp}
	if im.Config.MaxSize > 0 && file.Stamp.Size > im.Config.MaxSize {
		rec.Reason = fmt.Sprintf("Size exceeds %d bytes", im.Config.MaxSize)
		slog.Info("skipping oversized book", "file", file.Path)
		return rec, Book{}, nil
	}
	f, err := im.Inbox.Open(file.Path)
	if err != nil {
		return rec, Book{}, err
	}
	defer f.Close()
	book, cover, parseErr := parseBook(f, file.Stamp.Size, file.Path)
	if parseErr != nil {
		var pathErr *os.PathError
		if errors.As(parseErr, &pathErr) {
			return rec, Book{}, parseErr
		}
	} else if len(im.Config.AcceptedLanguages) > 0 && !slices.Contains(im.Config.AcceptedLanguages, book.Language) {
		rec.Reason = fmt.Sprintf("Language %q excluded by filter", book.Language)
		slog.Info("skipping language", "file", file.Path, "language", book.Language)
		return rec, Book{}, nil
	}

	if im.LinkOriginals {
		if parseErr != nil {
			rec.Failed, rec.Reason = file.Path, parseErr.Error()
			return rec, Book{}, nil
		}
		return im.linkBook(file, f, book, cover)
	}

	dest := im.Library
	if parseErr != nil {
		dest = im.Failed
	}
	// Parse uses ReadAt, so the stream still starts at byte zero. Limit a
	// concurrent append and verify the source after the copy, before publishing.
	tmp, hash, err := storage.Stage(dest, io.NewSectionReader(f, 0, file.Stamp.Size), file.Stamp.Size)
	if err != nil {
		return rec, Book{}, err
	}
	defer dest.Remove(tmp)
	if err := im.VerifySource(file, f); err != nil {
		return rec, Book{}, err
	}
	if parseErr != nil {
		rec.Reason = parseErr.Error()
		slog.Warn("invalid book", "file", file.Path, "err", parseErr)
		rec.Failed = hash + "." + FormatOf(file.Path)
		return rec, Book{}, storage.Publish(dest, tmp, rec.Failed, hash)
	}

	im.identify(&book, file, hash)
	base := copies.base(book, im.state.Files)
	rec.Hash, rec.Path = hash, base+"."+book.Format
	if err := storage.Publish(dest, tmp, rec.Path, hash); err != nil {
		return rec, Book{}, err
	}
	book.Path = filepath.Join(im.Config.BookDir, rec.Path)
	if book.Format == "pdf" {
		// Read the verified copy, keeping random page reads off network shares.
		copyFile, err := im.Library.Open(rec.Path)
		if err != nil {
			return rec, Book{}, err
		}
		cover, err = pdfcover.FirstPage(copyFile, book.Size)
		copyFile.Close()
		if err != nil {
			rec.Reason = "PDF cover unavailable"
			slog.Warn(rec.Reason, "file", file.Path, "err", err)
		}
		book.HasCover = len(cover) > 0
	}
	if book.HasCover {
		rec.Cover = base + media.ImageExt(cover)
		if err := storage.Store(dest, rec.Cover, bytes.NewReader(cover), int64(len(cover))); err != nil {
			return rec, Book{}, err
		}
		book.CoverPath = filepath.Join(im.Config.BookDir, rec.Cover)
	}
	return rec, book, nil
}

func (im *Scanner) VerifySource(file Source, f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	current, err := im.Inbox.Lstat(file.Path)
	if err != nil || !os.SameFile(current, info) || storage.Stamp(info) != file.Stamp {
		return fmt.Errorf("source changed during import")
	}
	return nil
}

func (im *Scanner) identify(book *Book, file Source, hash string) {
	book.Hash, book.Added = hash, time.Unix(0, file.Stamp.Modified).In(im.Zone)
	book.OriginalName = filepath.Base(file.Path)
	if book.Title == "" {
		name := book.OriginalName
		book.Title = NormalizeName(strings.TrimSuffix(name, filepath.Ext(name)), false)
	}
}
