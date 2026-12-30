package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManageOriginals(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := options{input: input, output: output, lang: "en"}
	sub := "A + #1 %"
	check(t, os.Mkdir(filepath.Join(input, sub), 0700))
	name := filepath.Join(sub, "año.pdf")
	data := makePDF("Atlas")
	for _, file := range []string{name, "second.pdf"} {
		check(t, os.WriteFile(filepath.Join(input, file), data, 0600))
	}
	check(t, generate(opt, io.Discard))
	old := readCatalog(t, output)
	hash := old.Files[name].Hash
	page := string(readFile(t, filepath.Join(output, "manage.html")))
	for _, want := range []string{"Open source folder", "Delete file", "Confirm in the Booksing window"} {
		if !strings.Contains(page, want) {
			t.Fatal(want)
		}
	}
	a := fileAction{Name: name, Hash: hash, Action: "folder"}
	opened := ""
	check(t, a.perform(input, output, "en", func(path string) error { opened = path; return nil }))
	if opened != filepath.Join(input, sub) {
		t.Fatal(opened)
	}
	a.Action = "trash"
	reject := func(b fileAction) {
		t.Helper()
		if b.perform(input, output, "en", nil) == nil {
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
	check(t, err)
	check(t, os.WriteFile(path, bytes.Repeat([]byte("X"), len(data)), 0600))
	check(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
	reject(a)
	check(t, os.WriteFile(path, data, 0600))
	check(t, os.Chtimes(path, info.ModTime(), info.ModTime()))
	trash := filepath.Join(opened, recoveryDir)
	if os.Symlink(t.TempDir(), trash) == nil {
		reject(a)
		check(t, os.Remove(trash))
	}
	check(t, a.perform(input, output, "en", nil))
	reject(a)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal(err)
	}
	slots, err := os.ReadDir(trash)
	check(t, err)
	saved := filepath.Join(trash, slots[0].Name(), filepath.Base(path))
	if !bytes.Equal(readFile(t, saved), data) {
		t.Fatal("missing recovery copy")
	}
	b := readCatalog(t, output).Books[hash]
	if b.Path != "second.pdf" || len(b.Folders) != 1 || b.Folders[0] != "." || b.FirstSeen != old.Books[hash].FirstSeen {
		t.Fatal(b)
	}
	opt.audit = true
	check(t, generate(opt, io.Discard))
	a.Name = "second.pdf"
	check(t, a.perform(input, output, "en", nil))
	check(t, generate(opt, io.Discard))
	opt.audit = false
	check(t, generate(opt, io.Discard))
	if len(readCatalog(t, output).Books) != 0 {
		t.Fatal("reimported trash")
	}
	check(t, os.Rename(saved, path))
	check(t, generate(opt, io.Discard))
	if readCatalog(t, output).Books[hash].FirstSeen != b.FirstSeen {
		t.Fatal("lost age")
	}
}

func TestFileSession(t *testing.T) {
	s := fileSession{server: &http.Server{Addr: "127.0.0.1:1234"}, token: "secret", requests: make(chan fileAction, 1)}
	request := func(method, path, origin string) int {
		r := httptest.NewRequest(method, "http://"+s.server.Addr+path, strings.NewReader(`{"Action":"trash","Name":"one.pdf","Hash":"`+strings.Repeat("a", 64)+`"}`))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		return w.Code
	}
	if request("GET", "/secret", "null") != 404 || request("POST", "/secret", "https://example.org") != 404 || request("POST", "/wrong", "null") != 404 {
		t.Fatal("unexpected request accepted")
	}
	go func() { a := <-s.requests; a.reply <- "Cancelled" }()
	if request("POST", "/secret", "null") != 409 {
		t.Fatal("failed to report cancellation")
	}
}
