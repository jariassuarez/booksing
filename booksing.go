package main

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
)

const batchSize = 256

type importer struct {
	ctx                    context.Context
	exclude                map[string]bool
	inventory              map[string]receipt
	inbox, library, failed *os.Root
	linkOriginals          bool
	cfg                    configuration
	zone                   *time.Location
	writer                 bookWriter
	wake                   chan struct{}
	state                  scanState
	dirty                  bool
}

// A single loop owns all scans and the checkpoint. Multiple uploads during
// one scan need only one follow-up scan.
func (im *importer) refreshLoop() {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		im.refresh()
		select {
		case <-ticker.C:
		case <-im.wake:
		}
	}
}

func (im *importer) schedule() {
	select {
	case im.wake <- struct{}{}:
	default:
	}
}

type source struct {
	path  string
	stamp fileStamp
}

type outcome struct {
	source
	book   Book
	record receipt
	err    error
	cached bool
}

type scanStats struct {
	Indexed, Duplicates, Rejected, Skipped, Errors int
}

func (im *importer) refresh() scanStats {
	start := time.Now()
	stats := im.index(im.scan())
	if stats.Indexed+stats.Duplicates+stats.Rejected+stats.Errors > 0 {
		slog.Info("import scan", "indexed", stats.Indexed, "duplicates", stats.Duplicates,
			"rejected", stats.Rejected, "skipped", stats.Skipped, "errors", stats.Errors,
			"elapsed", time.Since(start))
	}
	return stats
}

// scan is shared by the standalone generator and the optional server.
// The caller drains results before updating the source receipts.
func (im *importer) scan() <-chan outcome {
	jobs := make(chan source, im.cfg.Workers)
	results := make(chan outcome, batchSize)
	go func() {
		defer close(jobs)
		im.discover(jobs, results)
	}()
	var workers sync.WaitGroup
	var copies copyPaths
	for i := 0; i < im.cfg.Workers; i++ {
		workers.Go(func() {
			for file := range jobs {
				if im.ctx != nil && im.ctx.Err() != nil {
					continue
				}
				rec, book, err := im.process(file, &copies)
				results <- outcome{source: file, record: rec, book: book, err: err}
			}
		})
	}
	go func() {
		workers.Wait()
		close(results)
	}()

	return results
}

func (im *importer) discover(jobs chan<- source, results chan<- outcome) {
	err := fs.WalkDir(im.inbox.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if im.ctx != nil && im.ctx.Err() != nil {
			return fs.SkipAll
		}
		file := source{path: filepath.FromSlash(name)}
		if d != nil && d.IsDir() && (im.exclude[file.path] || strings.EqualFold(d.Name(), recoveryDir)) {
			return fs.SkipDir
		}
		if err != nil {
			results <- outcome{source: file, err: err}
			return nil
		}
		if _, known := im.inventory[file.path]; im.inventory != nil && !known {
			return nil
		}
		format := formatOf(name)
		if !d.Type().IsRegular() || contentTypes[format] == "" {
			return nil
		}
		// Office lock files share the original extension.
		if strings.HasPrefix(d.Name(), "~$") && (format == "docx" || strings.HasPrefix(format, "xls")) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			results <- outcome{source: file, err: err}
			return nil
		}
		if !info.Mode().IsRegular() {
			return nil
		}
		file.stamp = stamp(info)
		if rec, ok := im.state.Files[file.path]; ok && rec.File == file.stamp && im.present(rec) {
			results <- outcome{source: file, record: rec, cached: true}
		} else {
			jobs <- file
		}
		return nil
	})
	if err != nil {
		results <- outcome{err: err}
	}
}

// Only the collector writes the next checkpoint. A duplicate in the same scan
// shares its batch's outcome. A failed batch leaves every source retryable.
func (im *importer) index(results <-chan outcome) scanStats {
	var stats scanStats
	next := make(map[string]receipt, len(im.state.Files))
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
		if err := im.writer.AddBooks(batch); err != nil {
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
		case res.err != nil:
			stats.Errors++
			slog.Error("import failed", "file", res.path, "err", res.err)
			continue
		case res.cached:
			stats.Skipped++
		case res.book.Hash == "":
			stats.Rejected++
		default:
			hash := res.book.Hash
			if _, found := seen[hash]; found {
				stats.Duplicates++
			} else {
				seen[hash] = false
				batch = append(batch, res.book)
				if len(batch) == batchSize {
					flush()
				}
			}
		}
		next[res.path] = res.record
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

func (p *copyPaths) base(book Book, previous map[string]receipt) string {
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

func (im *importer) process(file source, copies *copyPaths) (receipt, Book, error) {
	rec := receipt{File: file.stamp}
	if im.cfg.MaxSize > 0 && file.stamp.Size > im.cfg.MaxSize {
		rec.Reason = fmt.Sprintf("Size exceeds %d bytes", im.cfg.MaxSize)
		slog.Info("skipping oversized book", "file", file.path)
		return rec, Book{}, nil
	}
	f, err := im.inbox.Open(file.path)
	if err != nil {
		return rec, Book{}, err
	}
	defer f.Close()
	book, cover, parseErr := parseBook(f, file.stamp.Size, file.path)
	if parseErr != nil {
		var pathErr *os.PathError
		if errors.As(parseErr, &pathErr) {
			return rec, Book{}, parseErr
		}
	} else if len(im.cfg.AcceptedLanguages) > 0 && !slices.Contains(im.cfg.AcceptedLanguages, book.Language) {
		rec.Reason = fmt.Sprintf("Language %q excluded by filter", book.Language)
		slog.Info("skipping language", "file", file.path, "language", book.Language)
		return rec, Book{}, nil
	}

	if im.linkOriginals {
		if parseErr != nil {
			rec.Failed, rec.Reason = file.path, parseErr.Error()
			return rec, Book{}, nil
		}
		return im.linkBook(file, f, book, cover)
	}

	dest := im.library
	if parseErr != nil {
		dest = im.failed
	}
	// Parse uses ReadAt, so the stream still starts at byte zero. Limit a
	// concurrent append and verify the source after the copy, before publishing.
	tmp, hash, err := stage(dest, io.NewSectionReader(f, 0, file.stamp.Size), file.stamp.Size)
	if err != nil {
		return rec, Book{}, err
	}
	defer dest.Remove(tmp)
	if err := im.verifySource(file, f); err != nil {
		return rec, Book{}, err
	}
	if parseErr != nil {
		rec.Reason = parseErr.Error()
		slog.Warn("invalid book", "file", file.path, "err", parseErr)
		rec.Failed = hash + "." + formatOf(file.path)
		return rec, Book{}, publish(dest, tmp, rec.Failed, hash)
	}

	im.identify(&book, file, hash)
	base := copies.base(book, im.state.Files)
	rec.Hash, rec.Path = hash, base+"."+book.Format
	if err := publish(dest, tmp, rec.Path, hash); err != nil {
		return rec, Book{}, err
	}
	book.Path = filepath.Join(im.cfg.BookDir, rec.Path)
	if book.Format == "pdf" {
		// Read the verified copy, keeping random page reads off network shares.
		copyFile, err := im.library.Open(rec.Path)
		if err != nil {
			return rec, Book{}, err
		}
		cover, err = pdfcover.FirstPage(copyFile, book.Size)
		copyFile.Close()
		if err != nil {
			rec.Reason = "PDF cover unavailable"
			slog.Warn(rec.Reason, "file", file.path, "err", err)
		}
		book.HasCover = len(cover) > 0
	}
	if book.HasCover {
		rec.Cover = base + media.ImageExt(cover)
		if err := store(dest, rec.Cover, bytes.NewReader(cover), int64(len(cover))); err != nil {
			return rec, Book{}, err
		}
		book.CoverPath = filepath.Join(im.cfg.BookDir, rec.Cover)
	}
	return rec, book, nil
}

func (im *importer) verifySource(file source, f *os.File) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	current, err := im.inbox.Lstat(file.path)
	if err != nil || !os.SameFile(current, info) || stamp(info) != file.stamp {
		return fmt.Errorf("source changed during import")
	}
	return nil
}

func (im *importer) identify(book *Book, file source, hash string) {
	book.Hash, book.Added = hash, time.Unix(0, file.stamp.Modified).In(im.zone)
	book.OriginalName = filepath.Base(file.path)
	if book.Title == "" {
		name := book.OriginalName
		book.Title = normalizeName(strings.TrimSuffix(name, filepath.Ext(name)), false)
	}
}
