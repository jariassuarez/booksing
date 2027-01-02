package catalog

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"html/template"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Only text between the generated tags is editable. In particular a change
// to an attribute, a link, a tag or any script must still fail verification.
var (
	titleText  = regexp.MustCompile(`<title>([^<]*)</title>`)
	headerText = regexp.MustCompile(`<header><strong>([^<]*)</strong>`)
	heading    = regexp.MustCompile(`<h1>([^<]*)</h1>`)
)

type pageEdits struct{ title, header []byte }

func (e pageEdits) apply(page []byte) []byte {
	t, h := titleText.FindSubmatchIndex(page), headerText.FindSubmatchIndex(page)
	if t == nil || h == nil || t[3] > h[2] {
		return page
	}
	title, header := e.title, e.header
	if title == nil {
		title = page[t[2]:t[3]]
	}
	if header == nil {
		header = page[h[2]:h[3]]
	}
	return slices.Concat(page[:t[2]], title, page[t[3]:h[2]], header, page[h[3]:])
}

// The manifest always records the generated page's digest. Restore just
// these two fields in memory and verify every other byte before carrying
// edits into a new page. This also verifies pages from version 1 catalogs.
func (c *catalog) pageEdits(path, digest string) (pageEdits, bool) {
	if digest == "" || filepath.Ext(path) != ".html" {
		return pageEdits{}, false
	}
	f, err := c.root.Open(path)
	if err != nil {
		return pageEdits{}, false
	}
	defer f.Close()
	// Reader pages can be large. Only inspect the start and stream the rest.
	prefix, err := io.ReadAll(io.LimitReader(f, 1<<20))
	if err != nil {
		return pageEdits{}, false
	}
	title, header, h1 := titleText.FindSubmatch(prefix), headerText.FindSubmatch(prefix), heading.FindSubmatch(prefix)
	if title == nil || header == nil || h1 == nil || !utf8.Valid(title[1]) || !utf8.Valid(header[1]) {
		return pageEdits{}, false
	}
	// All pages except the main shelf use the escaped heading as the tab prefix.
	label := h1[1]
	if path == "index.html" {
		label = []byte("Biblioteca")
		if bytes.Contains(prefix, []byte(`<html lang="en">`)) {
			label = []byte("Library")
		}
	}
	// html/template also encodes plus signs in text nodes.
	name := []byte(strings.ReplaceAll(template.HTMLEscapeString(c.old.LibraryName), "+", "&#43;"))
	original := pageEdits{title: slices.Concat(label, []byte(" · "), name), header: name}
	h := sha256.New()
	h.Write(original.apply(prefix))
	if _, err := io.Copy(h, f); err != nil || fmt.Sprintf("%x", h.Sum(nil)) != digest {
		return pageEdits{}, false
	}
	var edits pageEdits
	if !bytes.Equal(title[1], original.title) {
		edits.title = title[1]
	}
	if !bytes.Equal(header[1], original.header) {
		edits.header = header[1]
	}
	return edits, true
}
