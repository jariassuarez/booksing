package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"html/template"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/media"
	"github.com/jariassuarez/booksing/v12/internal/pdfcover"
)

// Standalone catalogs need the digest for duplicates and audits. Stream the
// source into the hash without staging a second copy, even temporarily.
func (im *importer) linkBook(file source, f *os.File, book Book, cover []byte) (receipt, Book, error) {
	rec := receipt{File: file.stamp, Path: file.path}
	h := sha256.New()
	if _, err := io.CopyN(h, f, file.stamp.Size); err != nil {
		return rec, Book{}, err
	}
	rec.Hash = fmt.Sprintf("%x", h.Sum(nil))
	im.identify(&book, file, rec.Hash)
	if book.Format == "pdf" {
		var err error
		cover, err = pdfcover.FirstPage(f, book.Size)
		if err != nil {
			rec.Reason = "PDF cover unavailable"
		}
	} else if book.HasCover {
		cover = media.Thumbnail(cover)
	}
	if err := im.verifySource(file, f); err != nil {
		return rec, Book{}, err
	}
	book.HasCover = len(cover) > 0
	if book.HasCover {
		rec.Cover = "covers/" + rec.Hash + ".jpg"
		if err := store(im.library, rec.Cover, bytes.NewReader(cover), int64(len(cover))); err != nil {
			return rec, Book{}, err
		}
	}
	return rec, book, nil
}

// Build a file URL from an absolute filesystem path. A Windows share uses
// the server as the authority, while drive paths need a leading slash.
func originalURL(absolute string) template.URL {
	path := filepath.ToSlash(absolute)
	if unc, ok := strings.CutPrefix(path, "//?/UNC/"); ok {
		path = "//" + unc
	} else {
		path = strings.TrimPrefix(path, "//?/")
	}
	u := url.URL{Scheme: "file"}
	if unc, ok := strings.CutPrefix(path, "//"); ok {
		host, rest, _ := strings.Cut(unc, "/")
		u.Host, u.Path = host, "/"+rest
	} else if strings.HasPrefix(path, "/") {
		u.Path = path
	} else {
		u.Path = "/" + path
	}
	// Only the fixed file scheme above is trusted. URL.String encodes the path
	// and html/template still escapes the result for the href attribute.
	return template.URL(u.String())
}
