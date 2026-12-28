package main

import (
	"errors"
	"os"
)

var ErrNotFound = errors.New("book not found")

type SearchResult struct {
	Items []Book
	Total int64
}

type booksingApp struct {
	searchDB searchDB
	library  *os.Root
	importer *importer
	cfg      configuration
}

type bookWriter interface {
	AddBooks([]Book) error
}

type searchDB interface {
	bookWriter
	GetBookCount() (int64, error)
	GetBooks(string, int64, int64) (*SearchResult, error)
	GetBook(string) (*Book, error)
}
