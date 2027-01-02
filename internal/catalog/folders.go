package catalog

import (
	"slices"
	"strings"

	"golang.org/x/text/collate"
)

type folderNode struct {
	folderLink
	Children []*folderNode
	Books    []*catalogItem
	Count    int
	last     *catalogItem
}

type filterOptions struct {
	Mode string
	Tree *folderNode
}

// Use the full path as the identity of each branch. Books arrive in title
// order, so all copies of a book visit their shared ancestors consecutively.
func (l Language) filters(mode string, books []*catalogItem, order *collate.Collator) filterOptions {
	root := &folderNode{folderLink: folderLink{Name: l.Text("Todas las carpetas", "All folders")}}
	nodes := map[string]*folderNode{"": root}
	for _, book := range books {
		// Keep empty branches selectable when coming from the main shelf.
		include := mode != "text" || book.textIndex() != nil
		if include {
			root.Count++
		}
		for _, path := range book.Folders {
			parent := root
			for _, part := range l.breadcrumbs(path) {
				node := nodes[part.Path]
				if node == nil {
					node = &folderNode{folderLink: part}
					nodes[part.Path] = node
					parent.Children = append(parent.Children, node)
				}
				if include && node.last != book {
					node.Count++
					node.last = book
				}
				parent = node
			}
			if mode == "shelf" {
				parent.Books = append(parent.Books, book)
			}
		}
	}
	for _, node := range nodes {
		slices.SortFunc(node.Children, func(a, b *folderNode) int {
			if a.Path == "." || b.Path == "." {
				if a.Path == b.Path {
					return 0
				}
				if a.Path == "." {
					return -1
				}
				return 1
			}
			if n := order.CompareString(a.Name, b.Name); n != 0 {
				return n
			}
			return strings.Compare(a.Path, b.Path)
		})
	}
	return filterOptions{Mode: mode, Tree: root}
}
