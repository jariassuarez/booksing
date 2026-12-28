package main

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode"

	tk "modernc.org/tk9.0"
	_ "modernc.org/tk9.0/themes/azure"
)

//go:embed web/public/book.png
var bookIcon []byte

// All widget access stays on Tk's event thread. File processing and update
// requests run in the background. The progress queue stays bounded.
type desktop struct {
	desktopUpdates
	lang                                       uiLanguage
	input, output, libraryName                 *tk.TEntryWidget
	readers, pdfText, ocr                      *tk.VariableOpt
	optionsButton                              *tk.TButtonWidget
	optionsOpen                                bool
	index, scans                               *tk.TCheckbuttonWidget
	start, open, report, audit, repair, toggle *tk.TButtonWidget
	status                                     *tk.TLabelWidget
	bar                                        *tk.TProgressbarWidget
	controls                                   []*tk.Window
	translations                               []func(uiLanguage)
	running                                    bool
	resultDir                                  string
	updates                                    chan progress
	done                                       chan desktopResult
}

type desktopResult struct {
	message   string
	err       error
	installed bool
}

func launchDesktop() error {
	d := newDesktop()
	_, err := tk.NewTicker(80*time.Millisecond, d.poll)
	if err != nil {
		return err
	}
	tk.App.Wait()
	return nil
}

func newDesktop() *desktop {
	tk.ActivateTheme("azure light")
	tk.App.WmTitle("Booksing " + version)
	tk.App.IconPhoto(tk.NewPhoto(tk.Data(bookIcon)))
	d := &desktop{lang: "es", updates: make(chan progress, 1), done: make(chan desktopResult, 1)}
	frame := tk.TFrame(tk.Padding(24))
	tk.Pack(frame, tk.Fill("both"), tk.Expand(true))
	tk.GridColumnConfigure(frame, 0, tk.Weight(1))
	place := func(w tk.Widget, row, col, span int, sticky string, pad int) {
		tk.Grid(w, tk.Row(row), tk.Column(col), tk.Columnspan(span), tk.Sticky(sticky), tk.Pady(pad))
	}
	translate := func(w *tk.Window, es, en string) {
		d.translations = append(d.translations, func(lang uiLanguage) { w.Configure(tk.Txt(lang.text(es, en))) })
	}
	place(frame.TLabel(tk.Txt("Booksing"), tk.Font("TkDefaultFont", 22, "bold"), tk.Foreground("#155b47")), 0, 0, 1, "w", 0)
	help := frame.TLabel(tk.Wraplength(545), tk.Foreground("#53675e"))
	translate(help.Window, "Usa una carpeta vacía o una biblioteca de Booksing. Mantén la carpeta de entrada accesible para abrir los libros.", "Choose an empty folder or an existing Booksing library. Keep the input folder accessible to open your books.")
	place(help, 6, 0, 2, "w", 8)
	menu := frame.TFrame(tk.Padding("0 6 0 0"))
	tk.GridColumnConfigure(menu, 0, tk.Weight(1))
	d.optionsButton = frame.TButton(tk.Command(func() {
		d.optionsOpen = !d.optionsOpen
		if d.optionsOpen {
			tk.GridRemove(help.Window)
			place(menu, 6, 0, 2, "ew", 0)
			// Tk grows the window downwards from its original position.
			tk.App.Center()
		} else {
			tk.GridRemove(menu.Window)
			tk.Grid(help)
		}
		d.optionsLabel()
	}))
	place(d.optionsButton, 0, 1, 1, "e", 0)
	language := menu.TLabel(tk.Font("TkDefaultFont", 10, "bold"))
	translate(language.Window, "Idioma de la aplicación y del catálogo", "App and catalog language")
	place(language, 0, 0, 1, "w", 0)
	d.toggle = menu.TButton(tk.Command(func() {
		if d.lang == "es" {
			d.lang = "en"
		} else {
			d.lang = "es"
		}
		d.translate()
	}))
	translate(d.toggle.Window, "English", "Español")
	place(d.toggle, 0, 1, 1, "e", 0)
	subtitle := frame.TLabel()
	translate(subtitle.Window, "Crea un catálogo HTML con enlaces a tus libros originales.", "Build an HTML catalog that links to your original books.")
	place(subtitle, 1, 0, 2, "w", 5)

	folder := func(row int, es, en string, existing bool) *tk.TEntryWidget {
		label := frame.TLabel(tk.Font("TkDefaultFont", 10, "bold"))
		translate(label.Window, es, en)
		place(label, row, 0, 2, "w", 6)
		entry := frame.TEntry(tk.Width(52), tk.Textvariable(""))
		tk.Grid(entry, tk.Row(row+1), tk.Column(0), tk.Sticky("ew"), tk.Padx("0 10"))
		button := frame.TButton(tk.Command(func() {
			opts := []tk.Opt{tk.Title(d.lang.text(es, en)), tk.Mustexist(existing), tk.Parent(tk.App)}
			if dir := entry.Textvariable(); dir != "" {
				opts = append(opts, tk.Initialdir(dir))
			}
			if dir := tk.ChooseDirectory(opts...); dir != "" {
				entry.Configure(tk.Textvariable(filepath.FromSlash(dir)))
			}
		}))
		translate(button.Window, "Elegir…", "Browse…")
		place(button, row+1, 1, 1, "ew", 0)
		d.controls = append(d.controls, entry.Window, button.Window)
		return entry
	}
	d.input = folder(2, "Carpeta de entrada", "Input folder", true)
	d.output = folder(4, "Carpeta de salida", "Output folder", false)
	nameLabel := menu.TLabel(tk.Font("TkDefaultFont", 10, "bold"))
	translate(nameLabel.Window, "Nombre de la biblioteca (cabecera y título de la pestaña)", "Library name (header and browser tab title)")
	place(nameLabel, 1, 0, 2, "w", 4)
	d.libraryName = menu.TEntry(tk.Textvariable(""))
	d.translations = append(d.translations, func(lang uiLanguage) {
		d.libraryName.Configure(tk.Placeholder(lang.text("Booksing o el nombre guardado", "Booksing or the saved name")))
	})
	place(d.libraryName, 2, 0, 2, "ew", 0)
	d.readers = tk.Variable("0")
	read := menu.TCheckbutton(d.readers)
	translate(read.Window, "Guardar texto EPUB y páginas de cómics (ocupa más espacio)", "Save EPUB text and comic pages (uses extra disk space)")
	place(read, 3, 0, 2, "w", 5)
	d.pdfText, d.ocr = tk.Variable("1"), tk.Variable("0")
	d.index = menu.TCheckbutton(d.pdfText, tk.Command(func() {
		if d.pdfText.Get() == "0" {
			d.ocr.Set("0")
		}
		d.optionsLabel()
	}))
	d.scans = menu.TCheckbutton(d.ocr, tk.Command(func() {
		if d.ocr.Get() == "1" {
			d.pdfText.Set("1")
		}
		d.optionsLabel()
	}))
	translate(d.index.Window, "Indexar texto de los PDF", "Index PDF text")
	translate(d.scans.Window, "OCR local para PDF escaneados (requiere Tesseract)", "Local OCR for scanned PDFs (requires Tesseract)")
	place(d.index, 4, 0, 2, "w", 2)
	place(d.scans, 5, 0, 2, "w", 2)
	d.controls = append(d.controls, d.optionsButton.Window, d.index.Window, d.scans.Window)
	d.desktopUpdates = newDesktopUpdates()
	d.updateButton = menu.TCheckbutton(d.autoUpdate, tk.Command(d.toggleUpdates))
	translate(d.updateButton.Window, "Buscar actualizaciones en GitHub al iniciar", "Check GitHub for updates at startup")
	place(d.updateButton, 6, 0, 2, "w", 4)
	d.bar = frame.TProgressbar(tk.Mode("determinate"), tk.Maximum(100))
	place(d.bar, 8, 0, 2, "ew", 9)
	d.status = frame.TLabel(tk.Wraplength(545), tk.Justify("left"))
	place(d.status, 9, 0, 2, "ew", 6)
	buttons := frame.TFrame()
	place(buttons, 10, 0, 2, "ew", 6)
	d.start = buttons.TButton(tk.Style("Accent.TButton"), tk.Command(func() { d.begin(false, false) }))
	d.open = buttons.TButton(tk.Command(func() { d.openPage("index.html") }))
	d.report = buttons.TButton(tk.Command(func() { d.openPage("report.html") }))
	translate(d.start.Window, "Generar HTML", "Generate HTML")
	translate(d.open.Window, "Abrir biblioteca", "Open library")
	translate(d.report.Window, "Ver informe", "View report")
	tk.Pack(d.start, d.open, d.report, tk.Side("left"), tk.Padx("0 6"))
	tools := menu.TFrame()
	place(tools, 7, 0, 2, "ew", 4)
	d.audit = tools.TButton(tk.Command(func() { d.begin(true, false) }))
	d.repair = tools.TButton(tk.Command(func() {
		if tk.MessageBox(tk.Type("yesno"), tk.Default("no"), tk.Icon("question"), tk.Title("Booksing"),
			tk.Msg(d.lang.text("¿Reparar la biblioteca? Los archivos modificados se guardarán por separado.", "Repair the library? Modified files will be preserved separately."))) == "yes" {
			d.begin(false, true)
		}
	}))
	translate(d.audit.Window, "Comprobar integridad", "Check integrity")
	translate(d.repair.Window, "Reparar…", "Repair…")
	tk.Pack(d.audit, d.repair, tk.Side("left"), tk.Padx("0 6"))
	d.controls = append(d.controls, d.libraryName.Window, read.Window, d.updateButton.Window, d.toggle.Window, d.start.Window, d.audit.Window, d.repair.Window)
	d.translate()
	d.busy(false)
	d.checkForUpdates()
	tk.WmProtocol(tk.App, "WM_DELETE_WINDOW", func() {
		if d.running {
			d.status.Configure(tk.Txt(d.lang.text("Espera a que termine el proceso antes de cerrar.", "Please wait for the operation to finish before closing.")))
			return
		}
		d.stopChecking()
		tk.Destroy(tk.App)
	})
	return d
}

func (d *desktop) translate() {
	for _, apply := range d.translations {
		apply(d.lang)
	}
	d.optionsLabel()
	d.status.Configure(tk.Txt("EPUB   ·   PDF   ·   CBZ   ·   CBR"))
}

func (d *desktop) optionsLabel() {
	label := d.lang.text("Opciones", "Options")
	if d.optionsOpen {
		label += " ▴"
	} else {
		if d.ocr.Get() == "1" {
			label += " · OCR"
		}
		label += " ▾"
	}
	d.optionsButton.Configure(tk.Txt(label))
}

func (d *desktop) busy(active bool) {
	d.running = active
	mode := "normal"
	if active {
		mode = "disabled"
	}
	for _, w := range d.controls {
		w.Configure(tk.State(mode))
	}
	if d.resultDir == "" {
		mode = "disabled"
	}
	d.open.Configure(tk.State(mode))
	d.report.Configure(tk.State(mode))
}

func (d *desktop) begin(audit, repair bool) {
	if d.running {
		return
	}
	opt := options{input: d.input.Textvariable(), output: d.output.Textvariable(), libraryName: d.libraryName.Textvariable(),
		noPDFText: d.pdfText.Get() == "0", ocr: d.ocr.Get() == "1",
		readers: d.readers.Get() == "1", lang: d.lang, audit: audit, repair: repair}
	if strings.TrimSpace(opt.input) == "" || strings.TrimSpace(opt.output) == "" {
		d.status.Configure(tk.Txt(d.lang.text("Elige las dos carpetas para continuar.", "Choose both folders to continue.")))
		return
	}
	d.resultDir = ""
	d.busy(true)
	d.bar.Configure(tk.Mode("indeterminate"))
	d.bar.Start()
	d.status.Configure(tk.Txt(d.lang.text("Revisando archivos…", "Checking files…")))
	var result desktopResult
	if audit {
		result.message = d.lang.text("Comprobación completada sin errores.", "Integrity check passed.")
	}
	opt.notify = func(p progress) {
		if p.summary != "" {
			result.message = p.summary
			return
		}
		select {
		case <-d.updates:
		default:
		}
		d.updates <- p
	}
	go func() {
		result.err = generate(opt, io.Discard)
		d.done <- result
	}()
}

func (d *desktop) poll() {
	if !d.running {
		d.pollUpdate()
		return
	}
	select {
	case result := <-d.done:
		d.bar.Stop()
		d.bar.Configure(tk.Mode("determinate"))
		select {
		case <-d.updates:
		default:
		}
		if result.err != nil {
			d.bar.Configure(tk.Value(0))
			result.message = d.lang.text("No se pudo completar la operación. ", "Could not finish. ") + result.err.Error()
		} else {
			if result.installed {
				d.installed = true
			} else {
				d.resultDir = d.output.Textvariable()
			}
			d.bar.Configure(tk.Value(100))
		}
		d.status.Configure(tk.Txt(visibleText(result.message)))
		d.busy(false)
	default:
		select {
		case p := <-d.updates:
			text := fmt.Sprintf(d.lang.text("Archivos revisados %d · %s", "Files checked %d · %s"), p.current, p.label)
			if p.total > 0 {
				d.bar.Stop()
				d.bar.Configure(tk.Mode("determinate"), tk.Value(100*p.current/p.total))
				text = fmt.Sprintf("%d / %d · %s", p.current, p.total, p.label)
			}
			d.status.Configure(tk.Txt(visibleText(text)))
		default:
		}
	}
}

func visibleText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func (d *desktop) openPage(name string) {
	file, err := filepath.Abs(filepath.Join(d.resultDir, name))
	if err == nil {
		_, err = os.Stat(file)
	}
	if err == nil && openBrowser(file) == nil {
		return
	}
	d.status.Configure(tk.Txt(visibleText(d.lang.text("Abre el archivo en tu navegador. ", "Open this file in your browser. ") + file)))
}

func openBrowser(address string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", address)
	case "darwin":
		cmd = exec.Command("open", address)
	default:
		cmd = exec.Command("xdg-open", address)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
