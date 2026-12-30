package main

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Keep the legacy Policy string for existing installations, but persist
// typed options so maintenance never has to guess the generation settings.
type scanSettings struct {
	MaxSize             int64
	Languages, Excluded []string
	Comics              bool
}

func (s catalogState) settings() (scanSettings, error) {
	if s.Settings != nil {
		return *s.Settings, nil
	}
	// Older v2 catalogs used fmt's quoted slice syntax, not JSON.
	size, rest, ok := strings.Cut(s.Policy, " [")
	n, err := strconv.ParseInt(size, 10, 64)
	var cfg scanSettings
	if !ok || err != nil {
		return cfg, fmt.Errorf("unknown catalog policy %q", s.Policy)
	}
	cfg.MaxSize = n
	for strings.HasPrefix(rest, `"`) {
		q, err := strconv.QuotedPrefix(rest)
		if err != nil {
			return cfg, err
		}
		lang, err := strconv.Unquote(q)
		if err != nil {
			return cfg, err
		}
		cfg.Languages = append(cfg.Languages, lang)
		rest = strings.TrimSpace(rest[len(q):])
	}
	switch rest {
	case "] true en", "] true es":
		cfg.Comics = true
	case "] false en", "] false es":
	default:
		return cfg, fmt.Errorf("unknown catalog policy %q", s.Policy)
	}
	return cfg, nil
}

func (c *catalog) restoreSettings() error {
	s := c.old
	cfg, err := s.settings()
	if err != nil {
		return err
	}
	o := &c.options
	o.lang = s.Language
	if o.lang == "" {
		o.lang = "es"
		if strings.HasSuffix(s.Policy, " en") {
			o.lang = "en"
		}
	}
	o.libraryName = s.LibraryName
	o.comicPages = cfg.Comics
	o.epubText = s.EPUBSearch || (s.LinkBase == "" && cfg.Comics)
	o.ocr = strings.HasPrefix(s.PDFMode, "ocr-")
	o.maxSize = cfg.MaxSize
	o.languages = strings.Join(cfg.Languages, ",")
	o.exclude = slices.Clone(cfg.Excluded)
	return nil
}

// Include the shared head and toolbar when invalidating detail and author pages.
var pageSignature = func() string {
	h := sha256.New()
	for _, file := range []string{"library.html", "filters.html"} {
		data, err := layouts.ReadFile("templates/" + file)
		if err != nil {
			panic(err)
		}
		h.Write(data)
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}()
