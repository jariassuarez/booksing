package catalog

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

type seriesLinks struct{ Previous, Next string }
type seriesGroup struct {
	Name            string
	Books           []catalogItem
	Gaps, Conflicts []string
}

func (c *catalog) renderSeries(next *catalogState) error {
	byName := map[string]*seriesGroup{}
	var groups []*seriesGroup
	for _, book := range next.Books {
		if book.Series == "" {
			continue
		}
		group := byName[book.Series]
		if group == nil {
			group = &seriesGroup{Name: book.Series}
			byName[book.Series] = group
			groups = append(groups, group)
		}
		group.Books = append(group.Books, book)
	}
	order := collate.New(language.Make(c.options.Lang.Text("es", "en")), collate.IgnoreCase, collate.Numeric)
	compare := func(a, b string) int {
		if n := order.CompareString(a, b); n != 0 {
			return n
		}
		return strings.Compare(a, b)
	}
	slices.SortFunc(groups, func(a, b *seriesGroup) int { return compare(a.Name, b.Name) })
	for _, group := range groups {
		books := group.Books
		slices.SortFunc(books, func(a, b catalogItem) int {
			if a.SeriesIndex == 0 && b.SeriesIndex != 0 {
				return 1
			}
			if b.SeriesIndex == 0 && a.SeriesIndex != 0 {
				return -1
			}
			if n := cmp.Compare(a.SeriesIndex, b.SeriesIndex); n != 0 {
				return n
			}
			if n := compare(a.Title, b.Title); n != 0 {
				return n
			}
			return strings.Compare(a.Hash, b.Hash)
		})
		// Interludes such as 1.5 are valid. Only flag absent positive integers
		// between known volumes, without expanding an arbitrarily large range.
		last := 0.0
		for i := 0; i < len(books); {
			number := books[i].SeriesIndex
			if number == 0 {
				break
			}
			end := i + 1
			for end < len(books) && books[end].SeriesIndex == number {
				end++
			}
			if end-i > 1 {
				group.Conflicts = append(group.Conflicts, fmt.Sprint(number))
			}
			if number > 0 && number == math.Trunc(number) {
				if last > 0 && number > last+1 {
					gap := fmt.Sprint(last + 1)
					if number > last+2 {
						gap += "–" + fmt.Sprint(number-1)
					}
					group.Gaps = append(group.Gaps, gap)
				}
				last = number
			}
			for _, b := range books[i:end] {
				if i > 0 {
					b.Navigation.Previous = books[i-1].Detail.Path
				}
				if end < len(books) && books[end].SeriesIndex != 0 {
					b.Navigation.Next = books[end].Detail.Path
				}
				next.Books[b.Hash] = b
			}
			i = end
		}
	}
	a, err := c.html("series.html", "series", groups, c.old.SeriesDirectory.Digest)
	next.SeriesDirectory = a
	return err
}
