package server

import (
	"errors"
	"os"

	"github.com/jariassuarez/booksing/v12/internal/importer"
)

var ErrNotFound = errors.New("book not found")

type SearchResult struct {
	Items []importer.Book
	Total int64
}

type booksingApp struct {
	searchDB searchDB
	library  *os.Root
	importer *importer.Scanner
	cfg      configuration
}

type searchDB interface {
	importer.Writer
	GetBookCount() (int64, error)
	GetBooks(string, int64, int64) (*SearchResult, error)
	GetBook(string) (*importer.Book, error)
}
