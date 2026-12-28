package officetext

import (
	"archive/zip"
	"encoding/xml"
	"io"
	"path"
	"slices"
	"strconv"
	"strings"
)

type archive struct {
	parts map[string]*zip.File
	used  uint64
}

// Charge every requested part against one budget, including repeated targets.
// Read to EOF to validate the ZIP checksum and catch truncated XML.
func (a *archive) read(name string, parse func(*xml.Decoder) error) error {
	part := a.parts[name]
	if part == nil {
		return errInvalid
	}
	if part.UncompressedSize64 > maxInput-a.used {
		return errLimit
	}
	a.used += part.UncompressedSize64
	f, err := part.Open()
	if err != nil {
		return err
	}
	defer f.Close()
	d := xml.NewDecoder(io.LimitReader(f, int64(part.UncompressedSize64)+1))
	if err := parse(d); err != nil {
		return err
	}
	for {
		if _, err := d.Token(); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// Word splits text into runs whenever formatting changes. Only explicit
// whitespace separates runs. Paragraphs in tables follow document order.
func (out *index) word(d *xml.Decoder) error {
	var text strings.Builder
	number := 0
	inParagraph := false
	for {
		token, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch el := token.(type) {
		case xml.StartElement:
			switch el.Name.Local {
			case "p":
				inParagraph = true
				number++
				text.Reset()
			case "t":
				if inParagraph {
					var run string
					if err := d.DecodeElement(&run, &el); err != nil {
						return err
					}
					if text.Len()+len(run) > 512<<10 {
						return errLimit
					}
					text.WriteString(run)
				}
			case "tab", "br", "cr":
				if inParagraph {
					text.WriteByte(' ')
				}
			case "del", "moveFrom", "drawing", "object", "pict":
				if err := d.Skip(); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if el.Name.Local == "p" && inParagraph {
				if err := out.add(strconv.Itoa(number), text.String()); err != nil {
					return err
				}
				inParagraph = false
			}
		}
	}
}

func attr(el xml.StartElement, name string) string {
	for _, a := range el.Attr {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func elements(d *xml.Decoder, name string, visit func(xml.StartElement) error) error {
	for {
		token, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if start, ok := token.(xml.StartElement); ok && start.Name.Local == name {
			if err := visit(start); err != nil {
				return err
			}
		}
	}
}

type sheetRef struct {
	name, id string
}

func (out *index) workbook(pkg *archive) error {
	var sheets []sheetRef
	err := pkg.read("xl/workbook.xml", func(d *xml.Decoder) error {
		return elements(d, "sheet", func(el xml.StartElement) error {
			name := clean(attr(el, "name"))
			if len(sheets) >= maxSheets || len(name) > 512 {
				return errLimit
			}
			sheets = append(sheets, sheetRef{name, attr(el, "id")})
			return nil
		})
	})
	if err != nil {
		return err
	}
	const rels = "xl/_rels/workbook.xml.rels"
	targets := make(map[string]string)
	if pkg.parts[rels] != nil {
		err = pkg.read(rels, func(d *xml.Decoder) error {
			return elements(d, "Relationship", func(el xml.StartElement) error {
				id := attr(el, "Id")
				target := attr(el, "Target")
				if len(targets) >= maxSheets*2 {
					return errLimit
				}
				if attr(el, "TargetMode") == "External" {
					return nil
				}
				if !strings.HasPrefix(target, "/") {
					target = "xl/" + target
				}
				target = strings.TrimPrefix(path.Clean(target), "/")
				if worksheetPath(target) {
					targets[id] = target
				}
				return nil
			})
		})
		if err != nil {
			return err
		}
	} else {
		// Some simple exporters omit relationships and number sheets in order.
		var paths []string
		for name := range pkg.parts {
			if worksheetPath(name) {
				paths = append(paths, name)
			}
		}
		if len(paths) > maxSheets {
			return errLimit
		}
		slices.Sort(paths)
		for i, name := range paths {
			if i >= len(sheets) {
				sheets = append(sheets, sheetRef{name: strings.TrimSuffix(path.Base(name), ".xml")})
			}
			sheets[i].id = name
			targets[name] = name
		}
	}
	var shared []string
	const stringsPart = "xl/sharedStrings.xml"
	if pkg.parts[stringsPart] != nil {
		err = pkg.read(stringsPart, func(d *xml.Decoder) error {
			return elements(d, "si", func(el xml.StartElement) error {
				if len(shared) >= maxEntries {
					return errLimit
				}
				var value richString
				if err := d.DecodeElement(&value, &el); err != nil {
					return err
				}
				shared = append(shared, value.String())
				return nil
			})
		})
		if err != nil {
			return err
		}
	}
	seen := map[string]bool{}
	for _, sheet := range sheets {
		target := targets[sheet.id]
		if target == "" || seen[target] {
			continue
		}
		seen[target] = true
		if err := pkg.read(target, func(d *xml.Decoder) error {
			return out.worksheet(d, sheet.name, shared)
		}); err != nil {
			return err
		}
	}
	return nil
}

func worksheetPath(name string) bool {
	return path.Dir(name) == "xl/worksheets" && path.Ext(name) == ".xml"
}

// Both inline and shared strings can have formatting runs. Omit phonetic
// annotations and unused shared strings from the search index.
type richString struct {
	Text string   `xml:"t"`
	Runs []string `xml:"r>t"`
}

func (s richString) String() string { return s.Text + strings.Join(s.Runs, "") }

func (out *index) worksheet(d *xml.Decoder, sheet string, shared []string) error {
	row := 0
	return elements(d, "row", func(start xml.StartElement) error {
		row++
		if ref := attr(start, "r"); ref != "" {
			n, err := strconv.Atoi(ref)
			if err != nil {
				return errInvalid
			}
			row = n
		}
		col := 0
		for {
			token, err := d.Token()
			if err != nil {
				return err
			}
			if end, ok := token.(xml.EndElement); ok && end.Name == start.Name {
				return nil
			}
			el, ok := token.(xml.StartElement)
			if !ok || el.Name.Local != "c" {
				continue
			}
			col++
			if ref := attr(el, "r"); ref != "" {
				n := 0
				for n < len(ref) && ref[n] >= 'A' && ref[n] <= 'Z' {
					n++
				}
				if n == 0 || n > 3 {
					return errInvalid
				}
				col = 0
				for _, c := range ref[:n] {
					col = col*26 + int(c-'A') + 1
				}
				r, err := strconv.Atoi(ref[n:])
				if err != nil {
					return errInvalid
				}
				row = r
			}
			var cell struct {
				Value  string     `xml:"v"`
				Inline richString `xml:"is"`
			}
			if err := d.DecodeElement(&cell, &el); err != nil {
				return err
			}
			value := cell.Value
			switch attr(el, "t") {
			case "s":
				i, err := strconv.Atoi(strings.TrimSpace(value))
				if err != nil || i < 0 || i >= len(shared) {
					return errInvalid
				}
				value = shared[i]
			case "inlineStr":
				value = cell.Inline.String()
			case "b":
				if value == "1" {
					value = "TRUE"
				} else if value == "0" {
					value = "FALSE"
				}
			}
			if err := out.cell(sheet, row, col, value); err != nil {
				return err
			}
		}
	})
}
