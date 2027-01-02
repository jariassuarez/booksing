package server

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

type searchIndex struct {
	added []importer.Book
	calls int
	fail  bool
}

func (m *searchIndex) AddBooks(b []importer.Book) error {
	m.calls++
	if m.fail {
		return errors.New("batch failed")
	}
	m.added = append(m.added, b...)
	return nil
}

func (m *searchIndex) GetBookCount() (int64, error) {
	if m.fail {
		return 0, errors.New("count unavailable")
	}
	return int64(len(m.added)), nil
}

func (m *searchIndex) GetBook(hash string) (*importer.Book, error) {
	for _, b := range m.added {
		if b.Hash == hash {
			return &b, nil
		}
	}
	return nil, ErrNotFound
}

func (m *searchIndex) GetBooks(q string, limit, offset int64) (*SearchResult, error) {
	if m.fail {
		return nil, errors.New("search unavailable")
	}
	return &SearchResult{Items: append([]importer.Book(nil), m.added...), Total: int64(len(m.added))}, nil
}

var indexTime = time.Unix(1600000000, 0)

func serverImporter(t testing.TB, base string, writer importer.Writer) *importer.Scanner {
	t.Helper()
	cfg := importer.Config{
		BookDir: filepath.Join(base, "library"), ImportDir: filepath.Join(base, "inbox"),
		FailDir: filepath.Join(base, "failed"), Workers: 4, Timezone: "UTC",
	}
	testutil.Check(t, cfg.PrepareDirs())
	root := func(name string) *os.Root {
		r, err := os.OpenRoot(name)
		testutil.Check(t, err)
		t.Cleanup(func() { r.Close() })
		return r
	}
	im := &importer.Scanner{Inbox: root(cfg.ImportDir), Library: root(cfg.BookDir), Failed: root(cfg.FailDir),
		Config: cfg, Writer: writer, Zone: time.UTC, Wake: make(chan struct{}, 1)}
	testutil.Check(t, im.LoadState(indexTime))
	return im
}
