package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"html/template"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/media"
)

type scanReader struct {
	ctx context.Context
	io.Reader
}

func (r scanReader) Read(p []byte) (int, error) {
	if r.ctx != nil && r.ctx.Err() != nil {
		return 0, r.ctx.Err()
	}
	return r.Reader.Read(p)
}

// Standalone catalogs need the digest for duplicates and audits. Stream the
// source into the hash without staging a second copy, even temporarily.
func (im *importer) linkBook(file source, f *os.File, book Book, cover []byte) (receipt, Book, error) {
	rec := receipt{File: file.stamp, Path: file.path}
	h := sha256.New()
	if _, err := io.CopyN(h, scanReader{im.ctx, f}, file.stamp.Size); err != nil {
		return rec, Book{}, err
	}
	rec.Hash = fmt.Sprintf("%x", h.Sum(nil))
	im.identify(&book, file, rec.Hash)
	// PDF covers are rendered together with text after deduplication.
	if book.HasCover {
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

// Resolve links from the HTML file's directory. The same tree may be
// mounted under another drive letter, an SMB share or a private HTTP root.
func originalLink(dir, absolute string) template.URL {
	rel, err := filepath.Rel(dir, absolute)
	if err != nil {
		// Different Windows drives or UNC shares have no relative path.
		return originalURL(absolute)
	}
	u := url.URL{Path: filepath.ToSlash(rel)}
	return template.URL(u.String())
}
