package catalog

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/storage"
	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

func TestManageOriginals(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := Options{Input: input, Output: output, Lang: "en"}
	sub := "A + #1 %"
	testutil.Check(t, os.Mkdir(filepath.Join(input, sub), 0700))
	name := filepath.Join(sub, "año.pdf")
	data := testutil.MakePDF("Atlas")
	for _, file := range []string{name, "second.pdf"} {
		testutil.Check(t, os.WriteFile(filepath.Join(input, file), data, 0600))
	}
	testutil.Check(t, Generate(opt, io.Discard))
	old := readCatalog(t, output)
	hash := old.Files[name].Hash
	page := string(testutil.ReadFile(t, filepath.Join(output, "manage.html")))
	for _, want := range []string{"Open source folder", "Delete file", "Confirm in the Booksing window"} {
		if !strings.Contains(page, want) {
			t.Fatal(want)
		}
	}
	a := FileAction{Name: name, Hash: hash, Action: "folder"}
	opened := ""
	testutil.Check(t, a.Perform(input, output, "en", func(path string) error { opened = path; return nil }))
	if opened != filepath.Join(input, sub) {
		t.Fatal(opened)
	}
	a.Action = "trash"
	reject := func(b FileAction) {
		t.Helper()
		if b.Perform(input, output, "en", nil) == nil {
			t.Fatal("unexpected success", b)
		}
	}
	bad := a
	bad.Hash = strings.Repeat("0", 64)
	reject(bad)
	bad = a
	bad.Name = "../other.pdf"
	reject(bad)
	path := filepath.Join(input, name)
	info, err := os.Stat(path)
	testutil.Check(t, err)
	testutil.Check(t, os.WriteFile(path, bytes.Repeat([]byte("X"), len(data)), 0600))
	testutil.Check(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
	reject(a)
	testutil.Check(t, os.WriteFile(path, data, 0600))
	testutil.Check(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
	trash := filepath.Join(opened, storage.RecoveryDir)
	if os.Symlink(t.TempDir(), trash) == nil {
		reject(a)
		testutil.Check(t, os.Remove(trash))
	}
	testutil.Check(t, a.Perform(input, output, "en", nil))
	reject(a)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	slots, err := os.ReadDir(trash)
	testutil.Check(t, err)
	saved := filepath.Join(trash, slots[0].Name(), filepath.Base(path))
	if !bytes.Equal(testutil.ReadFile(t, saved), data) {
		t.Fatal("missing recovery copy")
	}
	b := readCatalog(t, output).Books[hash]
	if b.Path != "second.pdf" || len(b.Folders) != 1 || b.Folders[0] != "." || b.FirstSeen != old.Books[hash].FirstSeen {
		t.Fatal(b)
	}
	opt.Audit = true
	testutil.Check(t, Generate(opt, io.Discard))
	a.Name = "second.pdf"
	testutil.Check(t, a.Perform(input, output, "en", nil))
	testutil.Check(t, Generate(opt, io.Discard))
	opt.Audit = false
	testutil.Check(t, Generate(opt, io.Discard))
	if len(readCatalog(t, output).Books) != 0 {
		t.Fatal("reimported trash")
	}
	testutil.Check(t, os.Rename(saved, path))
	testutil.Check(t, Generate(opt, io.Discard))
	if readCatalog(t, output).Books[hash].FirstSeen != b.FirstSeen {
		t.Fatal("lost age")
	}
}
