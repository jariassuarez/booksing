package catalog

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/media"
	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// The catalog stores corrections separately from the parsed values. Restoring
// the latter before each presentation pass makes aliases and edits reversible.
type sourceFields struct {
	Title, Author, Language, Series string
	SeriesIndex                     float64
	CoverPath, CoverDigest          string
}

func (item *catalogItem) restoreSource() {
	if base := item.Base; base != nil {
		item.Title, item.Author, item.Language = base.Title, base.Author, base.Language
		item.Series, item.SeriesIndex = base.Series, base.SeriesIndex
		item.CoverPath, item.CoverDigest = base.CoverPath, base.CoverDigest
		item.HasCover = item.CoverPath != ""
		item.Base = nil
	}
}

type bookEdit struct {
	Title, Author, Language, Series *string  `json:",omitempty"`
	SeriesIndex                     *float64 `json:",omitempty"`
	Preferred                       string   `json:",omitempty"`
	Cover                           []byte   `json:",omitempty"`
}

type editPatch struct {
	bookEdit
	Reset, RemoveCover bool
}
type editFile struct {
	Version int
	Books   map[string]editPatch
	Aliases map[string]string
}

func (c *catalog) importEdits(next *catalogState) error {
	f, err := os.Open(c.options.Apply)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 64<<20 {
		return errors.New("expected a Booksing JSON file up to 64 MiB")
	}
	var edits editFile
	decoder := json.NewDecoder(f)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&edits); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF || edits.Version != 1 || len(edits.Books)+len(edits.Aliases) == 0 {
		return errors.New(c.options.Lang.Text("No se reconoce el archivo de cambios.", "Unrecognized Booksing edits file."))
	}
	next.Edits = map[string]bookEdit{}
	maps.Copy(next.Edits, c.old.Edits)
	next.Aliases = map[string]string{}
	maps.Copy(next.Aliases, c.old.Aliases)
	for hash, patch := range edits.Books {
		if _, ok := next.Books[hash]; !ok {
			return fmt.Errorf("unknown book %q", hash)
		}
		if patch.Reset {
			delete(next.Edits, hash)
			continue
		}
		edit := patch.bookEdit
		for _, field := range []*string{edit.Title, edit.Author, edit.Language, edit.Series} {
			if field == nil {
				continue
			}
			*field = strings.TrimSpace(*field)
			if len(*field) > 4096 {
				return errors.New("metadata too long")
			}
		}
		if edit.Title != nil && *edit.Title == "" {
			return errors.New("empty title")
		}
		if edit.Author != nil && *edit.Author == "" {
			*edit.Author = "Unknown"
		}
		if n := edit.SeriesIndex; n != nil && (math.IsInf(*n, 0) || math.IsNaN(*n)) {
			return errors.New("invalid series number")
		}
		if edit.Preferred != "" && next.Files[edit.Preferred].Hash != hash {
			return fmt.Errorf("invalid original %q", edit.Preferred)
		}
		if len(edit.Cover) > 0 {
			if len(edit.Cover) > media.MaxImage {
				return errors.New("image exceeds 16 MiB")
			}
			edit.Cover = media.Thumbnail(edit.Cover)
			if edit.Cover == nil {
				return errors.New(c.options.Lang.Text("Portada no válida.", "Invalid cover image."))
			}
		} else if !patch.RemoveCover {
			edit.Cover = next.Edits[hash].Cover
		}
		// Omitted fields keep their existing override. In particular a cover
		// or preferred copy must not freeze an author's current alias.
		prior := next.Edits[hash]
		if edit.Title == nil {
			edit.Title = prior.Title
		}
		if edit.Author == nil {
			edit.Author = prior.Author
		}
		if edit.Series == nil {
			edit.Series = prior.Series
		}
		if edit.SeriesIndex == nil {
			edit.SeriesIndex = prior.SeriesIndex
		}
		if edit.Language == nil {
			edit.Language = prior.Language
		}
		next.Edits[hash] = edit
	}
	for from, to := range edits.Aliases {
		if strings.TrimSpace(from) == "" || len(from) > 4096 || len(to) > 4096 {
			return errors.New("invalid author alias")
		}
		if to = strings.TrimSpace(to); to == "" {
			delete(next.Aliases, from)
		} else {
			next.Aliases[from] = to
		}
	}
	for name := range next.Aliases {
		if _, err := next.resolveAuthor(name); err != nil {
			return err
		}
	}
	return nil
}

func (s *catalogState) resolveAuthor(name string) (string, error) {
	for i := 0; s.Aliases[name] != ""; i++ {
		if i >= len(s.Aliases) {
			return "", fmt.Errorf("circular author alias %q", name)
		}
		name = s.Aliases[name]
	}
	return name, nil
}

func (c *catalog) correct(b *catalogItem, next *catalogState) error {
	edit, ok := next.Edits[b.Hash]
	if !ok && next.Aliases[b.Author] == "" {
		return nil
	}
	b.Base = &sourceFields{b.Title, b.Author, b.Language, b.Series, b.SeriesIndex, b.CoverPath, b.CoverDigest}
	if edit.Title != nil {
		b.Title = *edit.Title
	}
	if edit.Author != nil {
		b.Author = *edit.Author
	}
	name, err := next.resolveAuthor(b.Author)
	if err != nil {
		return err
	}
	b.Author = name
	if edit.Language != nil {
		b.Language = importer.FixLang(*edit.Language)
	}
	if edit.Series != nil {
		b.Series = *edit.Series
	}
	if edit.SeriesIndex != nil {
		b.SeriesIndex = *edit.SeriesIndex
	}
	if b.Series == "" {
		b.SeriesIndex = 0
	}
	if len(edit.Cover) != 0 {
		path := fmt.Sprintf("covers/%s-custom-%x.jpg", b.Hash, sha256.Sum256(edit.Cover))
		a, err := c.write(path, edit.Cover, "")
		if err != nil {
			return err
		}
		b.HasCover, b.CoverPath, b.CoverDigest = true, a.Path, a.Digest
	}
	return nil
}

type copyLink struct {
	Name string
	URL  template.URL
}
type managedBook struct {
	Hash, Title, Author, Language, Series, ISBN, Format string
	SeriesIndex                                         float64
	Size                                                int64
	Detail, Cover, Preferred                            string
	Edited, CustomCover                                 bool
	Copies                                              []copyLink
	Issues                                              []string
	Similar                                             []string
}
type management struct {
	Books   []*managedBook
	Aliases map[string]string
	Extra   int64
}

func (c *catalog) renderManagement(next *catalogState, paths map[string][]string) error {
	tr := c.options.Lang.Text
	view := management{Aliases: next.Aliases}
	groups := map[string][]*managedBook{}
	key := func(value string) string {
		return norm.NFC.String(cases.Fold().String(strings.Join(strings.Fields(value), " ")))
	}
	for hash, item := range next.Books {
		edit, edited := next.Edits[hash]
		b := &managedBook{Hash: hash, Title: item.Title, Author: item.Author, Language: item.Language, Series: item.Series, SeriesIndex: item.SeriesIndex,
			ISBN: item.ISBN, Format: item.Format, Size: item.Size, Detail: item.Detail.Path, Cover: item.CoverPath, Edited: edited, CustomCover: len(edit.Cover) > 0}
		if next.Files[edit.Preferred].Hash == hash {
			b.Preferred = edit.Preferred
		}
		for _, name := range paths[hash] {
			b.Copies = append(b.Copies, copyLink{name, originalLink(c.options.Output, filepath.Join(next.Source, name))})
		}
		view.Extra += int64(len(b.Copies)-1) * item.Size
		if b.Author == "" || b.Author == "Unknown" {
			b.Issues = append(b.Issues, tr("Sin autor", "Missing author"))
		}
		if b.Language == "" {
			b.Issues = append(b.Issues, tr("Sin idioma", "Missing language"))
		}
		if b.Cover == "" {
			b.Issues = append(b.Issues, tr("Sin portada", "Missing cover"))
		}
		if b.Series != "" && b.SeriesIndex == 0 {
			b.Issues = append(b.Issues, tr("Sin número de serie", "Unnumbered volume"))
		}
		base := filepath.Base(item.Path)
		if b.Title == "" || key(b.Title) == key(importer.NormalizeName(strings.TrimSuffix(base, filepath.Ext(base)), false)) {
			b.Issues = append(b.Issues, tr("Título similar al nombre de archivo", "Title matches filename"))
		}
		if b.ISBN != "" {
			k := "isbn:" + strings.NewReplacer("-", "", " ", "").Replace(b.ISBN)
			groups[k] = append(groups[k], b)
		}
		if b.Author != "Unknown" && b.Title != "" {
			k := "title:" + key(b.Title) + "\x00" + key(b.Author)
			groups[k] = append(groups[k], b)
		}
		if b.Series != "" && b.SeriesIndex != 0 {
			k := fmt.Sprintf("volume:%s\x00%g", b.Series, b.SeriesIndex)
			groups[k] = append(groups[k], b)
		}
		view.Books = append(view.Books, b)
	}
	for k, group := range groups {
		if len(group) < 2 {
			continue
		}
		for _, b := range group {
			if strings.HasPrefix(k, "volume:") {
				b.Issues = append(b.Issues, tr("Número repetido", "Conflicting volume"))
				continue
			}
			b.Similar = append(b.Similar, k)
			slices.Sort(b.Similar)
		}
	}
	slices.SortFunc(view.Books, func(a, b *managedBook) int {
		if a.Title != b.Title {
			return strings.Compare(a.Title, b.Title)
		}
		return strings.Compare(a.Hash, b.Hash)
	})
	a, err := c.html("manage.html", "manage", view, c.old.Manage.Digest)
	next.Manage = a
	return err
}
