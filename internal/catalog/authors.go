package catalog

import (
	"crypto/sha256"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jariassuarez/booksing/v12/internal/storage"
	"github.com/jariassuarez/booksing/v12/internal/version"
	"golang.org/x/text/cases"
	"golang.org/x/text/collate"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

type shelf struct {
	Name, Prefix string
	Books        []*catalogItem
	TextSearch   bool
	Options      filterOptions
}

const shelfPageSize = 36

func (s shelf) FirstPage() []*catalogItem {
	return s.Books[:min(len(s.Books), shelfPageSize)]
}

// Only send the metadata needed to search and render later pages. The
// template encodes it in a non-executable JSON script with HTML escaping.
type shelfRecord struct {
	Title string `json:"title"`
	Href  string `json:"href"`
	Cover string `json:"cover,omitempty"`
	Data  struct {
		Kind      string   `json:"kind"`
		ISBN      string   `json:"isbn,omitempty"`
		Author    string   `json:"author"`
		Folders   []string `json:"folders"`
		Language  string   `json:"language,omitempty"`
		Publisher string   `json:"publisher,omitempty"`
		Series    string   `json:"series,omitempty"`
		Volume    float64  `json:"volume,omitempty"`
		Added     int64    `json:"added"`
		Size      int64    `json:"size"`
		Pages     int      `json:"pages"`
	} `json:"dataset"`
}

func (s shelf) More() []shelfRecord {
	rest := s.Books[len(s.FirstPage()):]
	records := make([]shelfRecord, len(rest))
	for i, b := range rest {
		r := &records[i]
		r.Title, r.Href = b.Title, s.Prefix+b.Detail.Path
		if b.CoverPath != "" {
			r.Cover = s.Prefix + b.CoverPath
		}
		r.Data.Kind, r.Data.ISBN, r.Data.Author, r.Data.Folders = b.Format, b.ISBN, b.Author, b.Folders
		r.Data.Language, r.Data.Publisher, r.Data.Series = b.Language, b.Publisher, b.Series
		r.Data.Size, r.Data.Pages = b.Size, b.Pages
		r.Data.Volume, r.Data.Added = b.SeriesIndex, b.FirstSeen
	}
	return records
}

type authorEntry struct {
	Name, Path string
	Books      []*catalogItem
}

type authorSection struct {
	Initial string
	Authors []*authorEntry
}

type authorRecord struct {
	Digest, Signature string
}

// Use the full displayed credit, never an approximate text search or a raw
// filesystem name. Case and equivalent Unicode spellings share one page.
func authorPath(name string) string {
	key := norm.NFC.String(cases.Fold().String(strings.Join(strings.Fields(name), " ")))
	return fmt.Sprintf("authors/%x.html", sha256.Sum256([]byte(key)))
}

func (l Language) authorName(name string) string {
	if name == "" || strings.EqualFold(name, "Unknown") {
		return l.Text("Autor desconocido", "Unknown author")
	}
	return norm.NFC.String(name)
}

func (l Language) initial(name string) string {
	r, _ := utf8.DecodeRuneInString(name)
	r = unicode.ToUpper(r)
	if !unicode.IsLetter(r) {
		return "#"
	}
	if r == 'Ñ' && l != "en" {
		return "Ñ"
	}
	base, _ := utf8.DecodeRuneInString(norm.NFD.String(string(r)))
	return string(base)
}

// Build all lists from the unique catalog items, including reused books.
func (c *catalog) renderShelves(next *catalogState) error {
	lang := c.options.Lang
	locale := language.Make(lang.Text("es", "en"))
	order := collate.New(locale, collate.IgnoreCase)
	folderOrder := collate.New(locale, collate.IgnoreCase, collate.Numeric)
	books := make([]*catalogItem, 0, len(next.Books))
	for _, b := range next.Books {
		books = append(books, &b)
	}
	slices.SortFunc(books, func(a, b *catalogItem) int {
		if n := order.CompareString(a.Title, b.Title); n != 0 {
			return n
		}
		return strings.Compare(a.Hash, b.Hash)
	})

	byPath := make(map[string]*authorEntry)
	for _, b := range books {
		path := authorPath(b.Author)
		if byPath[path] == nil {
			byPath[path] = &authorEntry{Name: lang.authorName(b.Author), Path: path}
		}
		// Share the directory's spelling across shelf and PDF filters. These
		// are presentation copies, so the manifest keeps the indexed credit.
		b.Author = byPath[path].Name
		byPath[path].Books = append(byPath[path].Books, b)
	}
	groups := make(map[string][]*authorEntry)
	next.AuthorPages = make(map[string]authorRecord, len(byPath))
	for path, entry := range byPath {
		if err := c.options.canceled(); err != nil {
			return err
		}
		initial := lang.initial(entry.Name)
		groups[initial] = append(groups[initial], entry)
		record, err := c.renderAuthor(entry, folderOrder)
		if err != nil {
			return err
		}
		next.AuthorPages[path] = record
	}
	// Remember ownership of retired pages without listing them. If a name
	// returns we can safely update our last output while preserving user edits.
	for path, prior := range c.old.AuthorPages {
		if byPath[path] == nil {
			next.AuthorPages[path] = authorRecord{Digest: prior.Digest}
		}
	}
	sections := make([]authorSection, 0, len(groups))
	for _, initial := range slices.SortedFunc(maps.Keys(groups), order.CompareString) {
		authors := groups[initial]
		slices.SortFunc(authors, func(a, b *authorEntry) int {
			if n := order.CompareString(a.Name, b.Name); n != 0 {
				return n
			}
			return strings.Compare(a.Path, b.Path)
		})
		sections = append(sections, authorSection{initial, authors})
	}
	var err error
	next.Authors, err = c.html("authors.html", "authors", sections, c.old.Authors.Digest)
	if err != nil {
		return err
	}
	options := lang.filters("shelf", books, folderOrder)
	next.FolderDirectory, err = c.html("folders.html", "folders", options.Tree, c.old.FolderDirectory.Digest)
	if err != nil {
		return err
	}
	search, err := c.renderTextSearch(books, next, folderOrder)
	if err != nil {
		return err
	}
	next.Index, err = c.html("index.html", "index", shelf{Books: books, TextSearch: search, Options: options}, c.old.Index.Digest)
	return err
}

func (c *catalog) renderAuthor(entry *authorEntry, order *collate.Collator) (authorRecord, error) {
	// Hash only metadata already in memory. An unchanged shelf needs one
	// existence check and no HTML generation or reads of the books themselves.
	h := sha256.New()
	fmt.Fprintf(h, "%s %s %q %q\n", version.Current, c.options.Lang.Text("es", "en"), c.options.LibraryName, entry.Name)
	for _, b := range entry.Books {
		fmt.Fprintln(h, b.Hash, b.Detail.Digest, b.FirstSeen)
	}
	signature := fmt.Sprintf("%x", h.Sum(nil))
	prior := c.old.AuthorPages[entry.Path]
	if c.old.PageSignature == pageSignature && prior.Signature == signature && storage.Regular(c.root, entry.Path, -1) {
		return prior, nil
	}
	options := c.options.Lang.filters("author", entry.Books, order)
	page, err := c.html(entry.Path, "index", shelf{Name: entry.Name, Prefix: "../", Books: entry.Books, Options: options}, prior.Digest)
	return authorRecord{Digest: page.Digest, Signature: signature}, err
}
