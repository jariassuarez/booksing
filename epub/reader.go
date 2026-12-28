package epub

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net/url"
	"path"
	"strings"

	"golang.org/x/net/html"
)

// Text follows the package spine and emits plain text only. Source markup,
// styles, scripts and remote resources never enter a generated HTML page.
func Text(r io.ReaderAt, size int64) (string, error) {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return "", err
	}
	doc, dir, err := readPackage(z)
	if err != nil {
		return "", err
	}
	paths := map[string]string{}
	for _, item := range doc.Items {
		u, err := url.Parse(item.Href)
		if item.ID != "" && err == nil && !u.IsAbs() && u.Host == "" {
			paths[item.ID] = path.Join(dir, u.Path)
		}
	}
	if len(doc.Spine) > 2048 {
		return "", errors.New("too many spine items")
	}
	var text strings.Builder
	remaining := int64(32 << 20)
	for _, item := range doc.Spine {
		name, ok := paths[item.Ref]
		if !ok {
			continue
		}
		data, err := readEntry(z, name, min(remaining, 4<<20))
		if err != nil {
			return "", err
		}
		remaining -= int64(len(data))
		appendText(&text, data)
	}
	s := strings.TrimSpace(text.String())
	if s == "" {
		return "", errors.New("no readable text in spine")
	}
	return s, nil
}

func appendText(text *strings.Builder, data []byte) {
	tok := html.NewTokenizer(bytes.NewReader(data))
	skip := ""
	for {
		kind := tok.Next()
		switch kind {
		case html.ErrorToken:
			text.WriteString("\n\n")
			return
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
			case "head", "script", "style", "svg", "noscript":
				if kind == html.StartTagToken {
					skip = tag
				}
			case "p", "br", "li", "div", "section", "h1", "h2", "h3", "h4", "h5", "h6":
				if kind != html.EndTagToken {
					text.WriteString("\n\n")
				}
			}
		case html.TextToken:
			if skip == "" {
				text.Write(tok.Text())
			}
		}
	}
}
