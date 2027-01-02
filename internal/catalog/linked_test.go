package catalog

import (
	"bytes"
	"encoding/json"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/testutil"
	"golang.org/x/net/html"
)

func readCatalog(t testing.TB, output string) catalogState {
	t.Helper()
	var state catalogState
	testutil.Check(t, json.Unmarshal(testutil.ReadFile(t, filepath.Join(output, catalogManifest)), &state))
	return state
}

// Parse the actual href as a browser would, independently of the link builder.
func checkOriginalLink(t testing.TB, page, output, original string) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(page))
	testutil.Check(t, err)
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
		testutil.Check(t, err)
		if importer.FormatOf(u.Path) != importer.FormatOf(original) {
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

func TestOriginalURL(t *testing.T) {
	for path, want := range map[string]string{
		"/mnt/libros/¿Qué? #1%.epub": "file:///mnt/libros/%C2%BFQu%C3%A9%3F%20%231%25.epub",
		"C:/My Books/A #1.pdf":       "file:///C:/My%20Books/A%20%231.pdf",
		"//server/share/My Book.cbz": "file://server/share/My%20Book.cbz",
		"//?/D:/My Books/a.pdf":      "file:///D:/My%20Books/a.pdf",
		"//?/UNC/server/a/b.cbr":     "file://server/a/b.cbr",
	} {
		if got := string(OriginalURL(filepath.FromSlash(path))); got != want {
			t.Errorf("%s became %q, want %q", path, got, want)
		}
	}
}

func TestLinkedCatalog(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	nested := filepath.Join("Crónicas 100% & más", "A+B #1")
	testutil.Check(t, os.MkdirAll(filepath.Join(input, nested), 0755))
	files := map[string][]byte{
		"A's cancio\u0301n & año #1 100%.epub": testutil.ReadFile(t, "../../testdata/import/odd-collection/A_G_Barnett-A_Staged_Death_A_Brock_Poole.epub"),
		"a.cbz":                                testutil.MakeZIP(t, testutil.ComicEntries(t)),
		"b.cbr":                                testutil.MakeRAR(testutil.ComicEntries(t)),
		"c.PDF":                                testutil.MakePDF("First"),
		"broken.pdf":                           []byte("rejected"),
	}
	for name, data := range files {
		testutil.Check(t, os.WriteFile(filepath.Join(input, nested, name), data, 0600))
	}
	args := []string{"-input", input, "-output", output}
	testutil.Check(t, RunCLI(args, io.Discard))
	state := readCatalog(t, output)
	if len(state.Books) != 4 || state.Files[filepath.Join(nested, "broken.pdf")].Failed == "" {
		t.Fatal("expected four originals and one rejection")
	}
	testutil.CheckCompactOutput(t, output, false)
	for _, b := range state.Books {
		page := string(testutil.ReadFile(t, filepath.Join(output, b.Detail.Path)))
		if strings.Contains(page, `id="read"`) || len(b.Images) != 0 || !b.HasCover {
			t.Errorf("expected a cover and no embedded reader for %s", b.Path)
		}
		checkOriginalLink(t, page, output, filepath.Join(input, b.Path))
	}
	testutil.Check(t, RunCLI(append(args, "-audit"), io.Discard))
	orig := filepath.Join(input, nested, "c.PDF")
	testutil.Check(t, os.WriteFile(orig, testutil.MakePDF("Edited"), 0600))
	if RunCLI(append(args, "-audit"), io.Discard) == nil {
		t.Fatal("changed original passed audit")
	}
	testutil.Check(t, RunCLI(append(args, "-repair"), io.Discard))
	testutil.Check(t, RunCLI(append(args, "-audit"), io.Discard))
	if !bytes.Equal(testutil.ReadFile(t, orig), testutil.MakePDF("Edited")) {
		t.Fatal("repair changed the original")
	}
	testutil.CheckCompactOutput(t, output, false)
}

func TestDuplicateOriginalLinks(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	opt := Options{Input: input, Output: output}
	comic := testutil.MakeZIP(t, testutil.ComicEntries(t))
	add := func(name string) { testutil.Check(t, os.WriteFile(filepath.Join(input, name), comic, 0600)) }
	expect := func(name string) {
		t.Helper()
		testutil.Check(t, Generate(opt, io.Discard))
		state := readCatalog(t, output)
		item := state.Books[state.Files[name].Hash]
		if len(state.Books) != 1 || item.Path != name {
			t.Fatal("expected one book linked to", name)
		}
		checkOriginalLink(t, string(testutil.ReadFile(t, filepath.Join(output, item.Detail.Path))), output, filepath.Join(input, name))
	}
	add("b.cbz")
	expect("b.cbz")
	add("a.cbz")
	expect("a.cbz")
	add("c.cbz")
	expect("a.cbz")
	testutil.Check(t, os.Remove(filepath.Join(input, "a.cbz")))
	expect("b.cbz")
	opt.Audit = true
	testutil.Check(t, Generate(opt, io.Discard))
}
