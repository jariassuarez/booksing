// Package comic lists and reads pages in single-volume ZIP and RAR comics.
// Archive names are used for sorting only. No entry is extracted to disk.
package comic

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"slices"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/media"
	"github.com/nwaples/rardecode/v2"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

type Info struct {
	Title, Writer, Publisher, Series, Summary, LanguageISO, Number string
}

type entry struct {
	name string
	size int64
	open func() (io.ReadCloser, error)
}

type Archive struct {
	pages []entry
	info  *entry
}

func (a *Archive) add(e entry) error {
	if strings.HasPrefix(path.Base(e.name), ".") || strings.HasPrefix(e.name, "__MACOSX/") {
		return nil
	}
	if strings.EqualFold(path.Base(e.name), "ComicInfo.xml") {
		a.info = &e
		return nil
	}
	switch strings.ToLower(path.Ext(e.name)) {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		if len(a.pages) >= 10000 || e.size < 0 || e.size > media.MaxImage {
			return errors.New("comic exceeds page or image size limit")
		}
		a.pages = append(a.pages, e)
	}
	return nil
}

func Open(r io.ReaderAt, size int64, format string) (*Archive, error) {
	var a Archive
	switch format {
	case "cbz":
		z, err := zip.NewReader(r, size)
		if err != nil {
			return nil, err
		}
		for _, f := range z.File {
			if f.Mode().IsRegular() {
				if err := a.add(entry{f.Name, int64(f.UncompressedSize64), f.Open}); err != nil {
					return nil, err
				}
			}
		}
	case "cbr":
		if err := a.listRAR(r, size); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown comic format %q", format)
	}
	if len(a.pages) == 0 {
		return nil, errors.New("comic contains no supported pages")
	}
	order := collate.New(language.Und, collate.Numeric, collate.IgnoreCase)
	slices.SortStableFunc(a.pages, func(x, y entry) int { return order.CompareString(x.name, y.name) })
	return &a, nil
}

func (a *Archive) listRAR(r io.ReaderAt, size int64) error {
	open := func() (*rardecode.Reader, error) {
		return rardecode.NewReader(io.NewSectionReader(r, 0, size), rardecode.MaxDictionarySize(32<<20))
	}
	rr, err := open()
	if err != nil {
		return err
	}
	for i := 0; ; i++ {
		h, err := rr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if !h.Mode().IsRegular() || h.LinkType != 0 {
			continue
		}
		if h.Encrypted {
			return errors.New("encrypted comic")
		}
		// Streams in a solid RAR may depend on earlier entries. Reopen using
		// the original descriptor and advance to the requested archive position.
		e := entry{name: h.Name, size: h.UnPackedSize, open: func() (io.ReadCloser, error) {
			reader, err := open()
			if err != nil {
				return nil, err
			}
			for j := 0; j <= i; j++ {
				if _, err := reader.Next(); err != nil {
					return nil, err
				}
			}
			return io.NopCloser(reader), nil
		}}
		if err := a.add(e); err != nil {
			return err
		}
	}
}

func (e entry) read(limit int64) ([]byte, error) {
	r, err := e.open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return media.Read(r, e.size, limit)
}

func (a *Archive) Metadata() Info {
	var info Info
	if a.info != nil {
		if data, err := a.info.read(1 << 20); err == nil {
			if xml.Unmarshal(data, &info) != nil {
				return Info{}
			}
		}
	}
	return info
}

func (a *Archive) Pages() int { return len(a.pages) }

// Page returns a one-based page in natural filename order.
func (a *Archive) Page(n int) ([]byte, error) {
	if n < 1 || n > len(a.pages) {
		return nil, errors.New("page out of range")
	}
	data, err := a.pages[n-1].read(media.MaxImage)
	if err != nil {
		return nil, err
	}
	if media.ImageExt(data) == "" {
		return nil, errors.New("unsupported page image")
	}
	return data, nil
}
