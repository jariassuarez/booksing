package epub

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/text/unicode/norm"
)

// Text returns just the visible text in reading order.
func Text(r io.ReaderAt, size int64) (string, error) {
	lines, err := Paragraphs(r, size)
	if err != nil {
		return "", err
	}
	for i, line := range lines {
		lines[i] = line[strings.LastIndexByte(line, '\t')+1:]
	}
	return strings.Join(lines, "\n\n"), nil
}

// Paragraphs follows the package spine. Each record has a section number,
// an optional heading and plain text. No source markup enters the reader.
func Paragraphs(r io.ReaderAt, size int64) ([]string, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, err
	}
	doc, dir, err := readPackage(z)
	if err != nil {
		return nil, err
	}
	paths := map[string]string{}
	for _, item := range doc.Items {
		u, err := url.Parse(item.Href)
		if item.ID != "" && err == nil && !u.IsAbs() && u.Host == "" {
			paths[item.ID] = path.Join(dir, u.Path)
		}
	}
	if len(doc.Spine) > 2048 {
		return nil, errors.New("too many spine items")
	}
	var lines []string
	remaining := int64(32 << 20)
	limit := 32 << 20
	for n, item := range doc.Spine {
		name, ok := paths[item.Ref]
		if !ok {
			continue
		}
		data, err := readEntry(z, name, min(remaining, 4<<20))
		if err != nil {
			return nil, err
		}
		remaining -= int64(len(data))
		heading, paragraphs := chapter(data)
		prefix := strconv.Itoa(n+1) + "\t" + heading + "\t"
		for _, text := range paragraphs {
			limit -= len(prefix) + len(text) + 1
			if len(lines) >= 250000 || limit < 0 {
				return nil, errors.New("EPUB text exceeds limit")
			}
			lines = append(lines, prefix+text)
		}
	}
	if len(lines) == 0 {
		return nil, errors.New("no readable text in spine")
	}
	return lines, nil
}

func chapter(data []byte) (string, []string) {
	var text strings.Builder
	var lines []string
	var heading, title string
	var inHeading, inTitle bool
	flush := func() {
		value := norm.NFC.String(strings.Join(strings.Fields(text.String()), " "))
		text.Reset()
		if value == "" {
			return
		}
		if inTitle {
			title = value
			return
		}
		if inHeading && heading == "" {
			heading = value
		}
		lines = append(lines, value)
	}
	tok := html.NewTokenizer(bytes.NewReader(data))
	skip := ""
	for {
		kind := tok.Next()
		switch kind {
		case html.ErrorToken:
			flush()
			if heading == "" {
				heading = title
			}
			if len(heading) > 512 {
				heading = string([]rune(heading)[:120]) + "…"
			}
			return heading, lines
		case html.StartTagToken, html.EndTagToken, html.SelfClosingTagToken:
			if kind == html.SelfClosingTagToken {
				tok.NextIsNotRawText()
			}
			raw, _ := tok.TagName()
			tag := string(raw)
			if skip != "" {
				if kind == html.EndTagToken && tag == skip {
					skip = ""
				}
				continue
			}
			switch tag {
			case "script", "style", "svg", "noscript":
				if kind == html.StartTagToken {
					skip = tag
				}
			case "title":
				flush()
				inTitle = kind == html.StartTagToken
			case "h1", "h2", "h3", "h4", "h5", "h6":
				flush()
				inHeading = kind == html.StartTagToken
			case "head", "body", "p", "br", "li", "div", "section", "tr", "td", "blockquote":
				flush()
			}
		case html.TextToken:
			if skip == "" {
				text.Write(tok.Text())
			}
		}
	}
}
