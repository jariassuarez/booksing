package catalog

import (
	"errors"
	"flag"
	"fmt"
	"io"
)

func RunCLI(args []string, out io.Writer) error {
	var opt Options
	flags := flag.NewFlagSet("booksing", flag.ContinueOnError)
	flags.SetOutput(out)
	flags.Usage = func() {
		fmt.Fprintln(out, "Launch Booksing with no arguments for the desktop window. Use -input and -output for automation, or booksing serve for the optional web server.")
		flags.PrintDefaults()
	}
	lang := flags.String("lang", "es", "catalog language (es or en)")
	verbose := flags.Bool("progress", false, "show stage, completed and remaining work")
	flags.StringVar(&opt.Input, "input", "", "source folder")
	flags.StringVar(&opt.Output, "output", "", "catalog folder")
	flags.StringVar(&opt.LibraryName, "name", "", "name in page headers and browser titles (default Booksing or the saved name)")
	flags.IntVar(&opt.workers, "workers", 0, "number of concurrent workers (0 selects automatically)")
	flags.Int64Var(&opt.maxSize, "max-size", 0, "maximum source bytes (0 for unlimited)")
	flags.StringVar(&opt.languages, "languages", "", "allowed languages separated by commas")
	flags.StringVar(&opt.retry, "retry", "", "retry a relative source path from report.html")
	flags.BoolVar(&opt.Audit, "audit", false, "verify the catalog without writing anything")
	flags.BoolVar(&opt.Repair, "repair", false, "verify and regenerate damaged or missing outputs")
	flags.BoolVar(&opt.readers, "readers", false, "include EPUB text and comic pages (uses additional disk space)")
	flags.BoolVar(&opt.EPUBText, "epub-text", false, "index and preview EPUB paragraphs")
	flags.BoolVar(&opt.ComicPages, "comic-pages", false, "include comic reader images")
	flags.BoolVar(&opt.RetryRejected, "retry-rejected", false, "retry all rejected files")
	flags.BoolVar(&opt.Relocate, "relocate", false, "verify a moved input folder and update original links")
	flags.StringVar(&opt.Apply, "apply", "", "apply a JSON file exported from Manage")
	flags.Func("exclude", "skip a relative input subfolder (repeatable)", func(path string) error {
		opt.Exclude = append(opt.Exclude, path)
		return nil
	})
	flags.BoolVar(&opt.OCR, "ocr", false, "use local Tesseract for PDF pages without text")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	maintenance := opt.Relocate || opt.Apply != ""
	if flags.NArg() != 0 || opt.Audit && (opt.Repair || opt.retry != "" || opt.RetryRejected) ||
		opt.Relocate && opt.Apply != "" || maintenance && (opt.Audit || opt.Repair || opt.retry != "" || opt.RetryRejected ||
		opt.OCR || opt.readers || opt.EPUBText || opt.ComicPages || opt.maxSize != 0 || opt.languages != "" || len(opt.Exclude) > 0 || opt.LibraryName != "") {
		return errors.New("use -help to see available options")
	}
	if opt.Input == "" || opt.Output == "" {
		return errors.New("both -input and -output are required for noninteractive generation")
	}
	if *lang != "es" && *lang != "en" {
		return errors.New("-lang must be es or en")
	}
	opt.Lang = Language(*lang)
	if *verbose {
		opt.Notify = func(p Progress) {
			if p.stage != "" {
				fmt.Fprintln(out, p.Text(opt.Lang))
			}
		}
	}
	return Generate(opt, out)
}
