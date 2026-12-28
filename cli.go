package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type uiLanguage string

func (l uiLanguage) text(es, en string) string {
	if l == "en" {
		return en
	}
	return es
}

type progress struct {
	current, total int
	label          string
	summary        string
}

type options struct {
	lang                   uiLanguage
	notify                 func(progress)
	input, output, retry   string
	libraryName            string
	workers                int
	maxSize                int64
	languages              string
	audit, repair, readers bool
	noPDFText, ocr         bool
}

func (opt options) update(p progress) {
	if opt.notify != nil {
		opt.notify(p)
	}
}

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return launchDesktop()
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-version") {
		fmt.Fprintln(out, "Booksing", version)
		return nil
	}
	if len(args) == 1 && args[0] == "serve" {
		return serve()
	}
	var opt options
	flags := flag.NewFlagSet("booksing", flag.ContinueOnError)
	flags.SetOutput(out)
	flags.Usage = func() {
		fmt.Fprintln(out, "Launch Booksing with no arguments for the desktop window. Use -input and -output for automation, or booksing serve for the optional web server.")
		flags.PrintDefaults()
	}
	lang := flags.String("lang", "es", "catalog language (es or en)")
	flags.StringVar(&opt.input, "input", "", "source folder")
	flags.StringVar(&opt.output, "output", "", "catalog folder")
	flags.StringVar(&opt.libraryName, "name", "", "name in page headers and browser titles (default Booksing or the saved name)")
	flags.IntVar(&opt.workers, "workers", 0, "number of concurrent workers (0 selects automatically)")
	flags.Int64Var(&opt.maxSize, "max-size", 0, "maximum source bytes (0 for unlimited)")
	flags.StringVar(&opt.languages, "languages", "", "allowed languages separated by commas")
	flags.StringVar(&opt.retry, "retry", "", "retry a relative source path from report.html")
	flags.BoolVar(&opt.audit, "audit", false, "verify the catalog without writing anything")
	flags.BoolVar(&opt.repair, "repair", false, "verify and regenerate damaged or missing outputs")
	flags.BoolVar(&opt.readers, "readers", false, "include EPUB text and comic pages (uses additional disk space)")
	pdfText := flags.Bool("pdf-text", true, "index PDF text for offline page search")
	flags.BoolVar(&opt.ocr, "ocr", false, "use offline RapidOCR for scanned PDF pages without text")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 || opt.audit && (opt.repair || opt.retry != "") {
		return errors.New("use -help to see available options")
	}
	if opt.input == "" || opt.output == "" {
		return errors.New("both -input and -output are required for noninteractive generation")
	}
	if *lang != "es" && *lang != "en" {
		return errors.New("-lang must be es or en")
	}
	opt.lang = uiLanguage(*lang)
	opt.noPDFText = !*pdfText
	return generate(opt, out)
}

// Resolve existing parents before creating any directories. An output path
// nested inside a source (including through a symlink) must never be scanned.
func resolveFolder(name string) (string, error) {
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

func generate(opt options, out io.Writer) error {
	input, err := resolveFolder(opt.input)
	if err != nil {
		return err
	}
	output, err := resolveFolder(opt.output)
	if err != nil {
		return err
	}
	if within(input, output) || within(output, input) {
		return errors.New(opt.lang.text("Usa carpetas separadas. Ninguna puede estar dentro de la otra.", "Choose separate input and output folders, neither inside the other."))
	}
	inbox, err := os.OpenRoot(input)
	if err != nil {
		return fmt.Errorf("%s: %w", opt.lang.text("No se pudo abrir la carpeta de entrada", "Cannot open the input folder"), err)
	}
	defer inbox.Close()
	if !opt.audit && !opt.repair {
		if err := os.MkdirAll(output, 0755); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close()
	c := catalog{root: root, options: opt, out: out}
	if !opt.audit {
		if err := c.preparePDFSearch(); err != nil {
			return err
		}
		if c.closeOCR != nil {
			defer c.closeOCR()
		}
	}
	if err := c.load(input); err != nil {
		return err
	}
	if c.old.LibraryName == "" {
		c.old.LibraryName = defaultLibraryName
	}
	c.options.libraryName = strings.TrimSpace(opt.libraryName)
	if c.options.libraryName == "" {
		c.options.libraryName = c.old.LibraryName
	}
	if opt.audit || opt.repair {
		issues, first := c.audit(inbox)
		if opt.audit {
			if issues != 0 {
				return fmt.Errorf(opt.lang.text("Problemas de integridad detectados (%d). Revisa %s", "Integrity issues found (%d). Check %s"), issues, first)
			}
			return nil
		}
	}
	cfg := configuration{ImportDir: input, Workers: opt.workers, MaxSize: opt.maxSize}
	if opt.languages != "" {
		cfg.AcceptedLanguages = strings.Split(opt.languages, ",")
	}
	if err := cfg.prepareScan(); err != nil {
		return err
	}
	im := importer{inbox: inbox, library: root, linkOriginals: true, cfg: cfg, zone: time.UTC}
	if err := c.build(&im); err != nil {
		return err
	}
	fmt.Fprintln(out, "Open", filepath.Join(output, "index.html"))
	return nil
}
