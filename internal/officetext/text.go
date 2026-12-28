// Package officetext extracts plain text without launching Office or running
// macros, following external links, or calculating formulas.
package officetext

import (
	"archive/zip"
	"errors"
	"io"
	"strconv"
	"strings"

	"golang.org/x/text/unicode/norm"
)

const (
	maxInput   = 64 << 20
	maxText    = 32 << 20
	maxEntries = 250000
	maxSheets  = 4096
)

var (
	errLimit   = errors.New("Office text exceeds indexing limit")
	errInvalid = errors.New("invalid Office content")
)

// Each nonempty paragraph or cell occupies one line. The final field is
// searchable text. The preceding fields identify a location in the original.
type index struct {
	lines []string
	size  int
}

// Extract returns the readable prefix and an error if extraction was partial.
func Extract(r io.ReaderAt, size int64, format string) ([]string, error) {
	var out index
	if format == "xls" {
		err := out.xls(r, size)
		return out.lines, err
	}
	z, err := zip.NewReader(r, size)
	if err != nil {
		return nil, err
	}
	pkg := archive{parts: make(map[string]*zip.File)}
	for _, file := range z.File {
		if _, exists := pkg.parts[file.Name]; exists {
			return nil, errInvalid
		}
		pkg.parts[file.Name] = file
	}
	switch format {
	case "docx":
		err = pkg.read("word/document.xml", out.word)
	case "xlsx", "xlsm":
		err = out.workbook(&pkg)
	default:
		err = errInvalid
	}
	return out.lines, err
}

func clean(s string) string {
	return norm.NFC.String(strings.Join(strings.Fields(s), " "))
}

func (out *index) add(location, text string) error {
	if len(text) > 512<<10 {
		return errLimit
	}
	text = clean(text)
	if text == "" {
		return nil
	}
	out.size += len(location) + len(text) + 2
	if out.size > maxText || len(out.lines) >= maxEntries {
		return errLimit
	}
	out.lines = append(out.lines, location+"\t"+text)
	return nil
}

func (out *index) cell(sheet string, row, col int, value string) error {
	if row < 1 || row > 1048576 || col < 1 || col > 16384 {
		return errInvalid
	}
	var letters [3]byte
	n := len(letters)
	for col > 0 {
		col--
		n--
		letters[n] = byte('A' + col%26)
		col /= 26
	}
	return out.add(sheet+"\t"+string(letters[n:])+strconv.Itoa(row), value)
}
