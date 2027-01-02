package catalog

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/storage"
	"golang.org/x/text/unicode/norm"
)

// The browser can discard impossible documents before opening a text file.
// Hash ASCII trigrams after the same accent folding as booksing.js. Collisions
// only add candidates. Short and non-Latin queries still use exact matching.
func searchFilter(lines []string) string {
	size := 0
	for _, line := range lines {
		size += len(line)
	}
	bits := make([]byte, min(2048, max(32, size/8)))
	for _, line := range lines {
		n, a, b := 0, 0, 0
		for _, r := range norm.NFD.String(line) {
			if r >= 0x300 && r <= 0x36f {
				continue
			}
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
				n = 0
				continue
			}
			if n >= 2 {
				bit := ((a*131+b)*131 + int(r)) % (8 * len(bits))
				bits[bit/8] |= 1 << (bit % 8)
			}
			a, b = b, int(r)
			n++
		}
	}
	return base64.StdEncoding.EncodeToString(bits)
}

// Upgrade existing indexes without reopening the original or rerunning OCR.
// A missing or unreadable filter must never prevent an exact search.
func (c *catalog) cachedFilter(index artifact) string {
	const prefix = `document.currentScript.pdfData="`
	f, err := c.root.Open(index.Path)
	if err != nil {
		return ""
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 48<<20 || info.Size() <= int64(len(prefix)+1) {
		return ""
	}
	digest := sha256.New()
	source := io.TeeReader(storage.ScanReader{Context: c.options.Context, Reader: f}, digest)
	header := make([]byte, len(prefix))
	if _, err = io.ReadFull(source, header); err != nil || string(header) != prefix {
		return ""
	}
	data := io.LimitReader(source, info.Size()-int64(len(prefix))-1)
	stream, err := gzip.NewReader(base64.NewDecoder(base64.StdEncoding, data))
	if err != nil {
		return ""
	}
	defer stream.Close()
	// The 32 MiB normalized text limit excludes PDF page separators.
	const limit = 33 << 20
	var text strings.Builder
	if n, err := io.Copy(&text, io.LimitReader(stream, limit+1)); err != nil || n > limit {
		return ""
	}
	if _, err = io.Copy(digest, f); err != nil || fmt.Sprintf("%x", digest.Sum(nil)) != index.Digest {
		return ""
	}
	return searchFilter([]string{text.String()})
}
