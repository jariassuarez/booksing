package officetext

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"strconv"
	"unicode/utf16"

	"github.com/richardlehane/mscfb"
)

func (out *index) xls(r io.ReaderAt, size int64) error {
	doc, err := mscfb.New(io.NewSectionReader(r, 0, size))
	if err != nil {
		return err
	}
	for _, f := range doc.File {
		if len(f.Path) > 0 || f.FileInfo().IsDir() || (f.Name != "Workbook" && f.Name != "Book") {
			continue
		}
		if f.Size > maxInput {
			return errLimit
		}
		data := make([]byte, f.Size)
		if _, err := io.ReadFull(f, data); err != nil {
			return err
		}
		return out.biff(data)
	}
	return errInvalid
}

// Excel 97–2003 (BIFF8). Only the workbook globals and worksheet cell
// records are relevant. Ignore embedded charts, macro sheets and VBA.
type records []byte

var le = binary.LittleEndian

func (r *records) next() (uint16, []byte, error) {
	b := *r
	if len(b) < 4 {
		return 0, nil, io.ErrUnexpectedEOF
	}
	end := 4 + int(le.Uint16(b[2:]))
	if end > len(b) {
		return 0, nil, io.ErrUnexpectedEOF
	}
	*r = b[end:]
	return le.Uint16(b), b[4:end], nil
}

func (out *index) biff(data records) error {
	var shared []string
	sheets := map[int]string{}
	globals := data
	for {
		kind, p, err := globals.next()
		if err != nil {
			return err
		}
		switch kind {
		case 0x0809: // BOF
			if len(p) < 4 || le.Uint16(p) != 0x0600 {
				return errInvalid
			}
		case 0x002f: // FilePass
			return errors.New("encrypted workbook")
		case 0x0085: // BoundSheet8
			if len(p) < 8 || len(sheets) >= maxSheets {
				return errInvalid
			}
			if p[5] == 0 {
				chars := biffString{p[8:], nil}
				name, err := chars.characters(int(p[6]), p[7])
				if err != nil {
					return err
				}
				sheets[int(le.Uint32(p))] = clean(name)
			}
		case 0x00fc: // SST
			if len(p) < 8 || shared != nil {
				return errInvalid
			}
			count := le.Uint32(p[4:])
			if count > maxEntries {
				return errLimit
			}
			shared = make([]string, count)
			s := biffString{p[8:], &globals}
			for i := range shared {
				shared[i], err = s.read()
				if err != nil {
					return err
				}
			}
		case 0x000a: // EOF for workbook globals
			return out.biffSheets(globals, len(data), sheets, shared)
		}
	}
}

// Traverse substreams once in file order. Sheet offsets identify names even
// when the workbook displays its tabs in a different order.
func (out *index) biffSheets(r records, size int, sheets map[int]string, shared []string) error {
	var sheet string
	var stringRow, stringCol int
	depth := 0
	for len(sheets) > 0 || depth > 0 {
		pos := size - len(r)
		kind, p, err := r.next()
		if err != nil {
			return err
		}
		if kind == 0x0809 {
			if depth == 0 {
				sheet = sheets[pos]
				delete(sheets, pos)
				stringRow = 0
			}
			depth++
			continue
		}
		if kind == 0x000a {
			if depth == 0 {
				return errInvalid
			}
			depth--
			continue
		}
		if sheet == "" || depth != 1 {
			continue
		}
		if kind == 0x0207 && stringRow != 0 { // STRING after a formula
			s := biffString{p, &r}
			value, err := s.read()
			if err != nil {
				return err
			}
			if err := out.cell(sheet, stringRow, stringCol, value); err != nil {
				return err
			}
			stringRow = 0
			continue
		}
		if len(p) < 6 {
			continue
		}
		row, col := int(le.Uint16(p))+1, int(le.Uint16(p[2:]))+1
		value := ""
		switch kind {
		case 0x00fd: // LabelSst
			if len(p) < 10 || int(le.Uint32(p[6:])) >= len(shared) {
				return errInvalid
			}
			value = shared[le.Uint32(p[6:])]
		case 0x0204: // Label
			s := biffString{p[6:], &r}
			value, err = s.read()
			if err != nil {
				return err
			}
		case 0x027e: // RK
			if len(p) < 10 {
				return errInvalid
			}
			value = rkNumber(p[6:])
		case 0x00bd: // MulRK
			if len(p) < 12 || len(p)%6 != 0 {
				return errInvalid
			}
			for i := 6; i+4 <= len(p)-2; i += 6 {
				if err := out.cell(sheet, row, col, rkNumber(p[i:])); err != nil {
					return err
				}
				col++
			}
			continue
		case 0x0205: // BoolErr
			if len(p) >= 8 && p[7] == 0 {
				value = boolean(p[6])
			}
		case 0x0203, 0x0006: // Number or the stored result of Formula
			if len(p) < 14 {
				return errInvalid
			}
			if kind == 0x0006 && le.Uint16(p[12:]) == 0xffff {
				switch p[6] {
				case 0:
					stringRow, stringCol = row, col
				case 1:
					value = boolean(p[8])
				}
			} else {
				value = strconv.FormatFloat(math.Float64frombits(le.Uint64(p[6:])), 'f', -1, 64)
			}
		default:
			continue
		}
		if err := out.cell(sheet, row, col, value); err != nil {
			return err
		}
	}
	return nil
}

func boolean(b byte) string {
	if b == 0 {
		return "FALSE"
	}
	return "TRUE"
}

func rkNumber(b []byte) string {
	rk := le.Uint32(b)
	n := math.Float64frombits(uint64(rk&^3) << 32)
	if rk&2 != 0 {
		n = float64(int32(rk) >> 2)
	}
	if rk&1 != 0 {
		n /= 100
	}
	return strconv.FormatFloat(n, 'f', -1, 64)
}

// A shared string table can span many CONTINUE records. Only a break in
// character data supplies a new compressed/UTF-16 flag at the next boundary.
type biffString struct {
	part []byte
	rest *records
}

func (s *biffString) advance() error {
	if s.rest == nil {
		return io.ErrUnexpectedEOF
	}
	kind, p, err := s.rest.next()
	if err != nil || kind != 0x003c || len(p) == 0 {
		return errInvalid
	}
	s.part = p
	return nil
}

func (s *biffString) read() (string, error) {
	if len(s.part) == 0 {
		if err := s.advance(); err != nil {
			return "", err
		}
	}
	if len(s.part) < 3 {
		return "", errInvalid
	}
	count, flags := int(le.Uint16(s.part)), s.part[2]
	s.part = s.part[3:]
	extra := 0
	if flags&8 != 0 {
		if len(s.part) < 2 {
			return "", errInvalid
		}
		extra = 4 * int(le.Uint16(s.part))
		s.part = s.part[2:]
	}
	if flags&4 != 0 {
		if len(s.part) < 4 {
			return "", errInvalid
		}
		extra += int(le.Uint32(s.part))
		s.part = s.part[4:]
	}
	value, err := s.characters(count, flags)
	if err != nil {
		return "", err
	}
	for extra > len(s.part) {
		extra -= len(s.part)
		if err := s.advance(); err != nil {
			return "", err
		}
	}
	s.part = s.part[extra:]
	return value, nil
}

func (s *biffString) characters(count int, flags byte) (string, error) {
	units := make([]uint16, count)
	for i := range units {
		if len(s.part) == 0 {
			if err := s.advance(); err != nil {
				return "", err
			}
			flags, s.part = s.part[0], s.part[1:]
		}
		if len(s.part) < 1+int(flags&1) {
			return "", errInvalid
		}
		units[i] = uint16(s.part[0])
		s.part = s.part[1:]
		if flags&1 != 0 {
			units[i] |= uint16(s.part[0]) << 8
			s.part = s.part[1:]
		}
	}
	return string(utf16.Decode(units)), nil
}
