package importer

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"

	"github.com/jariassuarez/booksing/v12/internal/media"
	"github.com/jariassuarez/booksing/v12/internal/storage"
)

// Standalone catalogs need the digest for duplicates and audits. Stream the
// source into the hash without staging a second copy, even temporarily.
func (im *Scanner) linkBook(file Source, f *os.File, book Book, cover []byte) (Receipt, Book, error) {
	rec := Receipt{File: file.Stamp, Path: file.Path}
	h := sha256.New()
	if _, err := io.CopyN(h, storage.ScanReader{Context: im.Context, Reader: f}, file.Stamp.Size); err != nil {
		return rec, Book{}, err
	}
	rec.Hash = fmt.Sprintf("%x", h.Sum(nil))
	im.identify(&book, file, rec.Hash)
	// PDF covers are rendered together with text after deduplication.
	if book.HasCover {
		cover = media.Thumbnail(cover)
	}
	if err := im.VerifySource(file, f); err != nil {
		return rec, Book{}, err
	}
	book.HasCover = len(cover) > 0
	if book.HasCover {
		rec.Cover = "covers/" + rec.Hash + ".jpg"
		if err := storage.Store(im.Library, rec.Cover, bytes.NewReader(cover), int64(len(cover))); err != nil {
			return rec, Book{}, err
		}
	}
	return rec, book, nil
}
