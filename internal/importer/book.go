package importer

import (
	"fmt"
	"html"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jariassuarez/booksing/v12/comic"
	"github.com/jariassuarez/booksing/v12/epub"
	"github.com/kennygrant/sanitize"
	"github.com/ledongthuc/pdf"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

var yearRemove = regexp.MustCompile(`\((1|2)[0-9]{3}\)`)
var drukRemove = regexp.MustCompile(`(?i)/ druk [0-9]+`)
var filenameSafe = regexp.MustCompile(`[^\p{L}\p{M}\p{N}\p{Zs}-]+`)

// Book represents a book record in the database, regular "book" data with extra metadata
type Book struct {
	Hash        string
	Format      string
	Pages       int
	Title       string
	Author      string
	Language    string
	Description string
	Added       time.Time
	Path        string
	Size        int64
	HasCover    bool
	CoverPath   string
	Publisher   string
	ISBN        string
	Series      string
	PublishDate time.Time
	SeriesIndex float64

	// The original basename is independent of the title and storage path.
	OriginalName string `json:",omitempty"`
}

var contentTypes = map[string]string{
	"epub": "application/epub+zip",
	"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	"xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	"xlsm": "application/vnd.ms-excel.sheet.macroEnabled.12",
	"xls":  "application/vnd.ms-excel",
	"pdf":  "application/pdf",
	"cbz":  "application/vnd.comicbook+zip",
	"cbr":  "application/vnd.comicbook-rar",
}

func ContentType(format string) string {
	return contentTypes[format]
}

func FormatOf(filename string) string {
	return strings.ToLower(strings.TrimPrefix(filepath.Ext(filename), "."))
}

// parseBook reads metadata without changing the source stream's offset.
func parseBook(r io.ReaderAt, size int64, filename string) (Book, []byte, error) {
	b := Book{Format: FormatOf(filename), Size: size}
	var cover []byte
	switch b.Format {
	case "epub":
		data, image, err := epub.Parse(r, size, "")
		if err != nil {
			return Book{}, nil, err
		}
		b.Title, b.Author, b.Language = data.Title, data.Author, data.Language
		b.Publisher, b.ISBN, b.PublishDate = data.Publisher, data.ISBN, data.PublishDate
		b.Description = html.UnescapeString(sanitize.HTML(data.Description))
		b.Series, b.SeriesIndex = data.Series, data.SeriesIndex
		cover = image
	case "pdf":
		if err := readPDF(r, &b); err != nil {
			return Book{}, nil, err
		}
	case "docx", "xlsx", "xlsm":
		image, err := readOffice(r, &b)
		if err != nil {
			return Book{}, nil, err
		}
		cover = image
	case "xls":
		if err := readXLS(r, &b); err != nil {
			return Book{}, nil, err
		}
	case "cbz", "cbr":
		archive, err := comic.Open(r, size, b.Format)
		if err != nil {
			return Book{}, nil, err
		}
		cover, err = archive.Page(1)
		if err != nil {
			return Book{}, nil, err
		}
		info := archive.Metadata()
		b.Title, b.Author, b.Language = info.Title, info.Writer, info.LanguageISO
		b.Publisher, b.Description = info.Publisher, info.Summary
		b.Series, b.Pages = info.Series, archive.Pages()
		if n, err := strconv.ParseFloat(info.Number, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) {
			b.SeriesIndex = n
		}
	default:
		return Book{}, nil, fmt.Errorf("unsupported format %q", b.Format)
	}

	if strings.TrimSpace(b.Title) != "" {
		b.Title = NormalizeName(b.Title, false)
	}
	b.Author = NormalizeName(b.Author, true)
	b.Language = FixLang(b.Language)
	b.HasCover = len(cover) > 0
	return b, cover, nil
}

func readPDF(r io.ReaderAt, b *Book) (err error) {
	// Object resolution in the PDF reader can panic on malformed input.
	defer func() {
		if e := recover(); e != nil {
			err = fmt.Errorf("invalid PDF metadata: %v", e)
		}
	}()
	reader, err := pdf.NewReader(r, b.Size)
	if err != nil {
		return err
	}
	b.Pages = reader.NumPage()
	if b.Pages < 1 {
		return fmt.Errorf("PDF has no pages")
	}
	info := reader.Trailer().Key("Info")
	b.Title, b.Author = info.Key("Title").Text(), info.Key("Author").Text()
	b.Description = info.Key("Subject").Text()
	b.Language = reader.Trailer().Key("Root").Key("Lang").Text()
	return nil
}

// The directory and stem are descriptive. The full digest distinguishes
// editions even when shortening their names makes them equal.
func GetBookPath(title, author string) string {
	name := func(s string) string {
		s = strings.Join(strings.Fields(filenameSafe.ReplaceAllString(norm.NFC.String(s), "")), "_")
		if s == "" {
			return "unknown"
		}
		// Leave room for both names, the digest and the extension in one
		// filesystem component without cutting through a UTF-8 character.
		end := min(len(s), 75)
		for end < len(s) && !utf8.RuneStart(s[end]) {
			end--
		}
		return s[:end]
	}
	author = name(author)
	title = name(title)
	initial := author[strings.LastIndexByte(author, '_')+1:]
	if initial == "" {
		initial = author
	}
	_, size := utf8.DecodeRuneInString(initial)
	return filepath.Join(initial[:size], author, fmt.Sprintf("%s-%s", author, title))
}

func FixLang(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "nld", "dutch", "nederlands", "nederland", "nl-nl", "nl_nl", "dut":
		return "nl"
	case "deutsch", "deutsche", "duits", "german", "ger", "deu", "de-de", "de_de":
		return "de"
	case "english", "engels", "eng", "en-us", "en-gb", "en-en", "en_us", "en_gb", "en_en", "us":
		return "en"
	}
	return s
}

func NormalizeName(s string, author bool) string {
	if strings.TrimSpace(s) == "" {
		return "Unknown"
	}
	s = cases.Title(language.Und, cases.NoLower).String(s)
	if author && strings.Contains(s, ",") {
		sParts := strings.Split(s, ",")
		if len(sParts) == 2 {
			s = strings.TrimSpace(sParts[1]) + " " + strings.TrimSpace(sParts[0])
		}
	}

	s = yearRemove.ReplaceAllString(s, "")
	s = drukRemove.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, ".", " ")
	s = strings.Map(func(in rune) rune {
		switch in {
		case '“', '‹', '”', '›':
			return '"'
		case '_':
			return ' '
		case '‘', '’':
			return '\''
		}
		return in
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
