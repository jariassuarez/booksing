package catalog

import (
	"maps"
	"slices"

	"github.com/jariassuarez/booksing/v12/internal/importer"
)

type change struct {
	Name, Title, Detail string
}
type changeGroup struct {
	Label string
	Items []change
}
type importReport struct {
	Groups []changeGroup
	Rows   []fileResult
}

// Count unique new and removed books by content. A replacement at the
// same path is one update. A move of unchanged bytes is neither.
func (c *catalog) report(next *catalogState) importReport {
	tr := c.options.Lang.Text
	r := importReport{Groups: []changeGroup{
		{Label: tr("Libros nuevos", "New books")},
		{Label: tr("Archivos actualizados", "Updated files")},
		{Label: tr("Libros retirados", "Removed books")},
		{Label: tr("Duplicados nuevos", "New duplicates")},
		{Label: tr("Rechazados", "Failed imports")},
	}}
	const (
		added = iota
		updated
		removed
		copies
		failed
	)
	add := func(kind int, path string, b catalogItem) {
		r.Groups[kind].Items = append(r.Groups[kind].Items, change{path, b.Title, b.Detail.Path})
	}
	replaced, seen := map[string]bool{}, map[string]bool{}
	for name, old := range c.old.Files {
		if old.Hash != "" && next.Files[name].Hash == old.Hash {
			seen[old.Hash] = true
		}
	}
	names := slices.Sorted(maps.Keys(next.Files))
	for _, name := range names {
		rec := next.Files[name]
		item := next.Books[rec.Hash]
		prior := c.old.Files[name]
		row := fileResult{Name: name, Reason: rec.Reason}
		switch {
		case rec.Failed != "":
			row.Status = tr("Rechazado", "Rejected")
			add(failed, name, catalogItem{Book: importer.Book{Title: rec.Reason}})
		case rec.Hash == "":
			row.Status = tr("Excluido", "Filtered")
		default:
			if item.Path == name {
				row.Status, row.Reason = tr("Indexado", "Indexed"), c.options.Lang.textReport(item)
			} else {
				row.Status = tr("Duplicado", "Duplicate")
				row.Reason = item.Path
			}
			if prior.Hash != "" && prior.Hash != rec.Hash {
				add(updated, name, item)
				replaced[prior.Hash] = true
				seen[rec.Hash] = true
			}
		}
		r.Rows = append(r.Rows, row)
	}
	for _, name := range names {
		hash := next.Files[name].Hash
		if hash == "" || c.old.Files[name].Hash != "" {
			continue
		}
		item := next.Books[hash]
		if _, existing := c.old.Books[hash]; !existing && !seen[hash] {
			add(added, name, item)
		} else if seen[hash] {
			add(copies, name, item)
		}
		seen[hash] = true
	}
	for _, hash := range slices.Sorted(maps.Keys(c.old.Books)) {
		if _, present := next.Books[hash]; !present && !replaced[hash] {
			b := c.old.Books[hash]
			b.Detail = artifact{}
			add(removed, b.Path, b)
		}
	}
	return r
}
