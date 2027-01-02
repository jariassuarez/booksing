package testutil

import (
	"bytes"
	"image/jpeg"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func CheckCompactOutput(t testing.TB, output string, readers bool) {
	t.Helper()
	Check(t, fs.WalkDir(os.DirFS(output), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch {
		case path == "books" || path == "failed":
			t.Errorf("unexpected copy directory %s", path)
		case readers && (strings.HasPrefix(path, "images/") || strings.HasPrefix(path, "epub-text/") && filepath.Ext(path) == ".js"):
		case path == "assets/catalog.css", path == "assets/booksing.js":
		case (strings.HasPrefix(path, "pdf-text/") || strings.HasPrefix(path, "office-text/")) && filepath.Ext(path) == ".js":
		case d.IsDir(), path == ".booksing-catalog.json", filepath.Ext(path) == ".html":
		case strings.HasPrefix(path, "covers/") && filepath.Ext(path) == ".jpg":
			cfg, err := jpeg.DecodeConfig(bytes.NewReader(ReadFile(t, filepath.Join(output, path))))
			Check(t, err)
			if cfg.Width > 480 || cfg.Height > 640 {
				t.Errorf("oversized cover %s", path)
			}
		default:
			t.Errorf("unexpected file %s", path)
		}
		return nil
	}))
}
