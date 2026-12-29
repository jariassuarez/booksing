package main

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/html"
)

func readCatalog(t testing.TB, output string) catalogState {
	t.Helper()
	var state catalogState
	check(t, json.Unmarshal(readFile(t, filepath.Join(output, catalogManifest)), &state))
	return state
}

// Parse the actual href as a browser would, independently of the link builder.
func checkOriginalLink(t testing.TB, page, output, original string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	check(t, err)
	detail := strings.Contains(page, `class="details"`)
	opened, download := false, false
	for node := range doc.Descendants() {
		if node.Type != html.ElementNode || node.Data != "a" {
			continue
		}
		var href, filename string
		for _, attr := range node.Attr {
			switch attr.Key {
			case "href":
				href = attr.Val
			case "download":
				filename = attr.Val
			}
		}
		u, err := url.Parse(href)
		check(t, err)
		if formatOf(u.Path) != formatOf(original) {
			continue
		}
		base := output
		if detail {
			base = filepath.Join(output, "pages")
		}
		got := filepath.Join(base, filepath.FromSlash(u.Path))
		if u.IsAbs() || u.Host != "" || u.RawQuery != "" || u.Fragment != "" || got != original {
			t.Fatalf("unexpected link %q for %q, resolved to %q", href, original, got)
		}
		if filename == "" {
			opened = true
		} else if filename == filepath.Base(original) {
			download = true
		} else {
			t.Fatalf("download name %q for %q", filename, original)
		}
	}
	if !opened || detail && !download {
		t.Fatalf("missing original or download link to %q", original)
	}
}

func checkCompactOutput(t testing.TB, output string, readers bool) {
	t.Helper()
	check(t, fs.WalkDir(os.DirFS(output), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case path == "books" || path == "failed":
			t.Errorf("unexpected copy directory %s", path)
		case readers && (strings.HasPrefix(path, "images/") || strings.HasPrefix(path, "epub-text/") && filepath.Ext(path) == ".js"):
		case path == "assets/catalog.css", path == "assets/booksing.js":
		case (strings.HasPrefix(path, "pdf-text/") || strings.HasPrefix(path, "office-text/")) && filepath.Ext(path) == ".js":
		case d.IsDir(), path == catalogManifest, filepath.Ext(path) == ".html":
		case strings.HasPrefix(path, "covers/") && filepath.Ext(path) == ".jpg":
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(readFile(t, filepath.Join(output, path))))
			check(t, err)
			if cfg.Width > 480 || cfg.Height > 640 {
				t.Errorf("oversized cover %s", path)
			}
		default:
			t.Errorf("unexpected file %s", path)
		}
		return nil
	}))
}

func TestOriginalURL(t *testing.T) {
	for path, want := range map[string]string{
		"/mnt/libros/¿Qué? #1%.epub": "file:///mnt/libros/%C2%BFQu%C3%A9%3F%20%231%25.epub",
		"C:/My Books/A #1.pdf":       "file:///C:/My%20Books/A%20%231.pdf",
		"//server/share/My Book.cbz": "file://server/share/My%20Book.cbz",
		"//?/D:/My Books/a.pdf":      "file:///D:/My%20Books/a.pdf",
		"//?/UNC/server/a/b.cbr":     "file://server/a/b.cbr",
	} {
		if got := string(originalURL(filepath.FromSlash(path))); got != want {
			t.Errorf("%s became %q, want %q", path, got, want)
		}
	}
}

func TestLinkedCatalog(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	nested := filepath.Join("Crónicas 100% & más", "A+B #1")
	check(t, os.MkdirAll(filepath.Join(input, nested), 0755))
	files := map[string][]byte{
		"A's cancio\u0301n & año #1 100%.epub": readFile(t, "testdata/import/odd-collection/A_G_Barnett-A_Staged_Death_A_Brock_Poole.epub"),
		"a.cbz":                                makeZIP(t, comicEntries(t)),
		"b.cbr":                                makeRAR(comicEntries(t)),
		"c.PDF":                                makePDF("First"),
		"broken.pdf":                           []byte("rejected"),
	}
	for name, data := range files {
		check(t, os.WriteFile(filepath.Join(input, nested, name), data, 0600))
	}
	args := []string{"-input", input, "-output", output}
	check(t, run(args, io.Discard))
	state := readCatalog(t, output)
	if len(state.Books) != 4 || state.Files[filepath.Join(nested, "broken.pdf")].Failed == "" {
		t.Fatal("expected four originals and one rejection")
	}
	checkCompactOutput(t, output, false)
	for _, b := range state.Books {
		page := string(readFile(t, filepath.Join(output, b.Detail.Path)))
		if strings.Contains(page, `id="read"`) || len(b.Images) != 0 || !b.HasCover {
			t.Errorf("expected a cover and no embedded reader for %s", b.Path)
		}
		checkOriginalLink(t, page, output, filepath.Join(input, b.Path))
	}
	check(t, run(append(args, "-audit"), io.Discard))
	orig := filepath.Join(input, nested, "c.PDF")
	check(t, os.WriteFile(orig, makePDF("Edited"), 0600))
	if run(append(args, "-audit"), io.Discard) == nil {
		t.Fatal("changed original passed audit")
	}
	check(t, run(append(args, "-repair"), io.Discard))
	check(t, run(append(args, "-audit"), io.Discard))
	if !bytes.Equal(readFile(t, orig), makePDF("Edited")) {
		t.Fatal("repair changed the original")
	}
	checkCompactOutput(t, output, false)
}

func TestDuplicateOriginalLinks(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := options{input: input, output: output}
	comic := makeZIP(t, comicEntries(t))
	add := func(name string) { check(t, os.WriteFile(filepath.Join(input, name), comic, 0600)) }
	expect := func(name string) {
		t.Helper()
		check(t, generate(opt, io.Discard))
		state := readCatalog(t, output)
		item := state.Books[state.Files[name].Hash]
		if len(state.Books) != 1 || item.Path != name {
			t.Fatal("expected one book linked to", name)
		}
		checkOriginalLink(t, string(readFile(t, filepath.Join(output, item.Detail.Path))), output, filepath.Join(input, name))
	}
	add("b.cbz")
	expect("b.cbz")
	add("a.cbz")
	expect("a.cbz")
	add("c.cbz")
	expect("a.cbz")
	check(t, os.Remove(filepath.Join(input, "a.cbz")))
	expect("b.cbz")
	opt.audit = true
	check(t, generate(opt, io.Discard))
}
