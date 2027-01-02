package catalog

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/storage"
)

type FileAction struct {
	Action, Name, Hash string
}

func (a FileAction) Perform(input, output string, lang Language, open func(string) error) error {
	input, err := ResolveFolder(input)
	if err != nil {
		return err
	}
	output, err = ResolveFolder(output)
	if err != nil {
		return err
	}
	invalid := errors.New(lang.Text("El archivo o la biblioteca ha cambiado. Vuelve a generar el HTML.", "File or library changed. Generate the HTML again."))
	if storage.Within(input, output) || storage.Within(output, input) || !filepath.IsLocal(a.Name) || filepath.Clean(a.Name) != a.Name || importer.ContentType(importer.FormatOf(a.Name)) == "" {
		return invalid
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close()
	c := catalog{root: root, options: Options{Input: input, Output: output, Lang: lang}, out: io.Discard}
	defer c.discardPending()
	if !storage.Regular(root, catalogManifest, -1) {
		return invalid
	}
	if err = c.load(input); err != nil {
		return err
	}
	rec := c.old.Files[a.Name]
	if c.old.Version != catalogVersion || c.old.Index.Path == "" || len(a.Hash) != 64 || rec.Hash != a.Hash || c.old.Books[a.Hash].Hash != a.Hash {
		return invalid
	}
	dir := filepath.Join(input, filepath.Dir(a.Name))
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || resolved != dir {
		return invalid
	}
	parent, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer parent.Close()
	if a.Action == "folder" {
		return open(dir)
	}
	if a.Action != "trash" {
		return invalid
	}
	name := filepath.Base(a.Name)
	before, err := parent.Lstat(name)
	if err != nil || !before.Mode().IsRegular() || storage.Stamp(before) != rec.File {
		return invalid
	}
	digest, err := fileDigest(parent, name)
	if err != nil || digest != a.Hash {
		return invalid
	}
	// Stage all page changes before touching the selected original.
	var moved string
	c.beforePublish = func() error {
		if err := parent.Mkdir(storage.RecoveryDir, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := parent.Lstat(storage.RecoveryDir)
		if err != nil || !info.IsDir() {
			return invalid
		}
		slot := filepath.Join(storage.RecoveryDir, rand.Text())
		if err = parent.Mkdir(slot, 0700); err != nil {
			return err
		}
		after, err := parent.Lstat(name)
		if err != nil || !os.SameFile(before, after) || storage.Stamp(after) != rec.File {
			return invalid
		}
		dest := filepath.Join(slot, name)
		if err := parent.Rename(name, dest); err != nil {
			return err
		}
		moved = filepath.Join(dir, dest)
		return nil
	}
	c.options.remove = a.Name
	err = c.republish(nil)
	if err != nil && moved != "" {
		return fmt.Errorf(lang.Text("Archivo movido a %q. Error al publicar el catálogo. Vuelve a generar el HTML. %w", "File moved to %q. Catalog publication failed. Generate the HTML again. %w"), moved, err)
	}
	return err
}

func (next *catalogState) forgetCopy(name string) {
	hash := next.Files[name].Hash
	delete(next.Files, name)
	item := next.Books[hash]
	item.Folders = nil
	for path, rec := range next.Files {
		if rec.Hash == hash {
			item.Folders = append(item.Folders, filepath.ToSlash(filepath.Dir(path)))
		}
	}
	if len(item.Folders) == 0 {
		delete(next.Books, hash)
		return
	}
	slices.Sort(item.Folders)
	item.Folders = slices.Compact(item.Folders)
	next.Books[hash] = item
}
