package catalog

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/storage"
)

type Language string

func (l Language) Text(es, en string) string {
	if l == "en" {
		return en
	}
	return es
}

type Options struct {
	Lang                                          Language
	Notify                                        func(Progress)
	Input, Output                                 string
	retry                                         string
	LibraryName                                   string
	workers                                       int
	maxSize                                       int64
	languages                                     string
	Audit, Repair                                 bool
	readers                                       bool
	OCR                                           bool
	EPUBText, ComicPages, Relocate, RetryRejected bool
	Apply                                         string
	remove                                        string
	Exclude                                       []string
	Context                                       context.Context
}

func (opt Options) canceled() error {
	if opt.Context != nil {
		return opt.Context.Err()
	}
	return nil
}

func (opt Options) update(p Progress) {
	if opt.Notify != nil {
		opt.Notify(p)
	}
}

// Resolve existing parents before creating any directories. An output path
// nested inside a source (including through a symlink) must never be scanned.
func ResolveFolder(name string) (string, error) {
	abs, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	parent, rest := abs, ""
	for {
		resolved, err := filepath.EvalSymlinks(parent)
		if err == nil {
			return filepath.Join(resolved, rest), nil
		}
		if !os.IsNotExist(err) || filepath.Dir(parent) == parent {
			return "", err
		}
		rest = filepath.Join(filepath.Base(parent), rest)
		parent = filepath.Dir(parent)
	}
}

func Generate(opt Options, out io.Writer) error {
	if opt.Context == nil {
		opt.Context = context.Background()
	}
	if opt.Lang == "" {
		opt.Lang = "es"
	}
	input, err := ResolveFolder(opt.Input)
	if err != nil {
		return err
	}
	output, err := ResolveFolder(opt.Output)
	if err != nil {
		return err
	}
	if storage.Within(input, output) || storage.Within(output, input) {
		return errors.New(opt.Lang.Text("Usa carpetas separadas. Ninguna puede estar dentro de la otra.", "Choose separate input and output folders, neither inside the other."))
	}
	inbox, err := os.OpenRoot(input)
	if err != nil {
		return fmt.Errorf("%s: %w", opt.Lang.Text("No se pudo abrir la carpeta de entrada", "Cannot open the input folder"), err)
	}
	defer inbox.Close()
	if !opt.Audit && !opt.Repair && !opt.Relocate && opt.Apply == "" {
		if err := os.MkdirAll(output, 0755); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close()
	opt.Output, opt.Input = output, input
	opt.EPUBText = opt.EPUBText || opt.readers
	opt.ComicPages = opt.ComicPages || opt.readers
	if err := opt.canceled(); err != nil {
		return err
	}
	exclude := make(map[string]bool)
	for _, path := range opt.Exclude {
		path = filepath.Clean(filepath.FromSlash(path))
		if !filepath.IsLocal(path) || path == "." {
			return fmt.Errorf(opt.Lang.Text("Subcarpeta no válida %q", "Invalid input subfolder %q"), path)
		}
		exclude[path] = true
	}
	c := catalog{root: root, options: opt, out: out}
	defer c.discardPending()
	if !opt.Audit && !opt.Repair && !opt.Relocate && opt.Apply == "" {
		if err := c.preparePDFSearch(); err != nil {
			return err
		}
	}
	if err := c.load(input); err != nil {
		return err
	}
	if c.old.LibraryName == "" {
		c.old.LibraryName = defaultLibraryName
	}
	c.options.LibraryName = strings.TrimSpace(opt.LibraryName)
	if c.options.LibraryName == "" {
		c.options.LibraryName = c.old.LibraryName
	}
	if opt.Relocate || opt.Apply != "" {
		return c.republish(inbox)
	}
	if opt.Repair {
		if err := c.restoreSettings(); err != nil {
			return err
		}
		opt = c.options
		clear(exclude)
		for _, path := range opt.Exclude {
			exclude[filepath.Clean(filepath.FromSlash(path))] = true
		}
		if err := c.preparePDFSearch(); err != nil {
			return err
		}
		if opt.OCR && c.pdfMode != c.old.PDFMode {
			return fmt.Errorf("repair requires %s", c.old.PDFMode)
		}
	}
	if opt.Audit || opt.Repair {
		issues, first := c.audit(inbox)
		if err := opt.canceled(); err != nil {
			return err
		}
		if opt.Audit {
			if issues != 0 {
				return fmt.Errorf(opt.Lang.Text("Problemas de integridad detectados (%d). Revisa %s", "Integrity issues found (%d). Check %s"), issues, first)
			}
			return nil
		}
	}
	cfg := importer.Config{ImportDir: input, Workers: opt.workers, MaxSize: opt.maxSize}
	if opt.languages != "" {
		cfg.AcceptedLanguages = strings.Split(opt.languages, ",")
	}
	if err := cfg.PrepareScan(); err != nil {
		return err
	}
	im := importer.Scanner{Inbox: inbox, Library: root, LinkOriginals: true, Config: cfg, Zone: time.UTC, Context: opt.Context, Exclude: exclude}
	// Older catalogs did not save folder exclusions. Keep repairs within
	// the saved inventory, including when new directories have appeared.
	if opt.Repair {
		im.Inventory = c.old.Files
	}
	if err := c.build(&im); err != nil {
		return err
	}
	fmt.Fprintln(out, "Open", filepath.Join(output, "index.html"))
	return nil
}
