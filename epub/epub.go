// Package epub reads book metadata and optional cover art without extracting an archive.
package epub

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/media"
	"github.com/moraes/isbn"
)

type Epub struct {
	Title       string    `json:"title"`
	Author      string    `json:"author"`
	Publisher   string    `json:"publisher"`
	Language    string    `json:"language"`
	HasCover    bool      `json:"has_cover"`
	CoverExt    string    `json:"-"`
	ISBN        string    `json:"isbn"`
	Series      string    `json:"series"`
	SeriesIndex float64   `json:"series_index"`
	Description string    `json:"description"`
	PublishDate time.Time `json:"publish_date"`
}

type meta struct {
	Name     string `xml:"name,attr"`
	Content  string `xml:"content,attr"`
	Property string `xml:"property,attr"`
	ID       string `xml:"id,attr"`
	Refines  string `xml:"refines,attr"`
	Text     string `xml:",chardata"`
}

type packageDocument struct {
	XMLName      xml.Name `xml:"package"`
	Titles       []string `xml:"metadata>title"`
	Creators     []string `xml:"metadata>creator"`
	Publishers   []string `xml:"metadata>publisher"`
	Languages    []string `xml:"metadata>language"`
	Descriptions []string `xml:"metadata>description"`
	Sources      []string `xml:"metadata>source"`
	Identifiers  []string `xml:"metadata>identifier"`
	Meta         []meta   `xml:"metadata>meta"`
	Dates        []struct {
		Event string `xml:"event,attr"`
		Text  string `xml:",chardata"`
	} `xml:"metadata>date"`
	Spine []struct {
		Ref string `xml:"idref,attr"`
	} `xml:"spine>itemref"`
	Items []struct {
		ID         string `xml:"id,attr"`
		Href       string `xml:"href,attr"`
		Properties string `xml:"properties,attr"`
	} `xml:"manifest>item"`
}

func ParseFile(filename string) (*Epub, []byte, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, nil, err
	}
	return Parse(file, info.Size(), filepath.Base(filename))
}

// Parse reads only the container, package document and referenced cover.
// The caller owns the reader. fallback is the title used for untitled books.
func Parse(r io.ReaderAt, size int64, fallback string) (*Epub, []byte, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, nil, err
	}
	opf, dir, err := readPackage(z)
	if err != nil {
		return nil, nil, err
	}
	book := &Epub{
		Title: first(opf.Titles), Author: first(opf.Creators),
		Publisher: first(opf.Publishers), Language: first(opf.Languages),
		Description: first(opf.Descriptions), PublishDate: opf.publication(),
	}
	if book.Title == "" {
		book.Title = fallback
	}
	for _, id := range append(opf.Sources, opf.Identifiers...) {
		id = strings.TrimPrefix(strings.TrimSpace(id), "urn:isbn:")
		if isbn.Validate(id) {
			book.ISBN = id
			break
		}
	}
	book.Series, book.SeriesIndex = opf.series()
	cover, ext := opf.cover(z, dir)
	book.HasCover, book.CoverExt = len(cover) > 0, ext
	return book, cover, nil
}

func readPackage(z *zip.Reader) (*packageDocument, string, error) {
	data, err := readEntry(z, "META-INF/container.xml", 256<<10)
	if err != nil {
		return nil, "", err
	}
	var container struct {
		Roots []struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	if err := xml.Unmarshal(data, &container); err != nil {
		return nil, "", err
	}
	if len(container.Roots) == 0 || container.Roots[0].Path == "" {
		return nil, "", errors.New("missing package path")
	}
	root := path.Clean(container.Roots[0].Path)
	data, err = readEntry(z, root, 4<<20)
	if err != nil {
		return nil, "", err
	}
	var opf packageDocument
	if err := xml.Unmarshal(data, &opf); err != nil {
		return nil, "", fmt.Errorf("package document: %w", err)
	}

	return &opf, path.Dir(root), nil
}

func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[0])
}

func readEntry(z *zip.Reader, name string, limit int64) ([]byte, error) {
	for _, f := range z.File {
		if f.Name != name {
			continue
		}
		if f.UncompressedSize64 > uint64(limit) {
			return nil, fmt.Errorf("%s exceeds %d bytes", name, limit)
		}
		r, err := f.Open()
		if err != nil {
			return nil, err
		}
		defer r.Close()
		return media.Read(r, int64(f.UncompressedSize64), limit)
	}
	return nil, fmt.Errorf("missing EPUB entry %q", name)
}

func (doc *packageDocument) cover(z *zip.Reader, dir string) ([]byte, string) {
	var coverID, href string
	for _, m := range doc.Meta {
		if m.Name == "cover" {
			coverID = m.Content
			break
		}
	}
	for _, item := range doc.Items {
		if coverID != "" && item.ID == coverID {
			href = item.Href
			break
		}
		for _, property := range strings.Fields(item.Properties) {
			if property == "cover-image" {
				href = item.Href
			}
		}
	}
	if href == "" {
		return nil, ""
	}
	u, err := url.Parse(href)
	if err != nil || u.IsAbs() || u.Host != "" {
		return nil, ""
	}
	data, err := readEntry(z, path.Join(dir, u.Path), media.MaxImage)
	if err != nil {
		return nil, ""
	}
	if ext := media.ImageExt(data); ext != "" {
		return data, ext
	}
	return nil, ""
}

func (doc *packageDocument) series() (string, float64) {
	var series, position string
	var collection *meta
	for i, m := range doc.Meta {
		switch m.Name {
		case "calibre:series":
			series = m.Content
		case "calibre:series_index":
			position = m.Content
		}
		if m.Property == "belongs-to-collection" && collection == nil {
			collection = &doc.Meta[i]
		}
	}
	if series == "" && collection != nil {
		series = collection.Text
		for _, m := range doc.Meta {
			if collection.ID == "" || m.Refines != "#"+collection.ID {
				continue
			}
			switch m.Property {
			case "group-position":
				position = m.Text
			case "collection-type":
				if strings.TrimSpace(m.Text) != "series" {
					return "", 0
				}
			}
		}
	}
	// Only infer a position from the label when no explicit number exists.
	if i := strings.LastIndexByte(series, '#'); i >= 0 && strings.TrimSpace(position) == "" {
		suffix := strings.TrimSpace(series[i+1:])
		if _, err := strconv.ParseFloat(suffix, 64); err == nil {
			series, position = series[:i], suffix
		}
	}
	index, err := strconv.ParseFloat(strings.TrimSpace(position), 64)
	if err != nil || math.IsNaN(index) || math.IsInf(index, 0) {
		index = 0
	}
	return strings.TrimSpace(series), index
}

func (doc *packageDocument) publication() time.Time {
	var date string
	for _, d := range doc.Dates {
		switch d.Event {
		case "original-publication", "published", "publication":
			return parsePublishDate(d.Text)
		case "":
			date = d.Text
		}
	}
	return parsePublishDate(date)
}

func parsePublishDate(s string) time.Time {
	s = strings.Replace(strings.TrimSpace(s), " ", "T", 1)
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05", time.DateOnly, "2006-01", "2006"} {
		if t, err := time.Parse(layout, s); err == nil {
			if _, err := t.MarshalJSON(); err == nil {
				return t
			}
		}
	}
	return time.Time{}
}
