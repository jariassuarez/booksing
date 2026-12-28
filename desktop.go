package main

import (
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode"

	tk "modernc.org/tk9.0"
)

//go:embed web/public/book.png
var bookIcon []byte

// All widget access stays on Tk's event thread. File processing and update
// requests run in the background. The progress queue stays bounded.
type desktop struct {
	desktopUpdates
	lang                                       uiLanguage
	input, output                              *tk.TComboboxWidget
	libraryName                                *tk.TEntryWidget
	recent                                     folderHistory
	readers, ocr                               *tk.VariableOpt
	optionsButton                              *tk.TButtonWidget
	optionsOpen                                bool
	scans                                      *tk.TCheckbuttonWidget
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

const (
	green = "#155b47"
	ink   = "#172521"
	muted = "#52655e"
	paper = "#faf9f5"
	rule  = "#cbd6cf"
)

// Use the built-in theme so the same colors work on both platforms. Base
// spacing on Tk's scaled system font and compact it on short displays.
func desktopStyle() (int, int) {
	tk.StyleThemeUse("clam")
	height, _ := strconv.Atoi(tk.WinfoScreenHeight(tk.App))
	width, _ := strconv.Atoi(tk.WinfoScreenWidth(tk.App))
	font := tk.GetNamedFont("TkDefaultFont")
	line := font.MetricsLinespace(tk.App)
	gap := max(3, min(line/3, height/105))
	formWidth := min(max(480, font.Measure(tk.App, "0")*64), width-14*gap)
	tk.StyleConfigure(".", tk.Background(paper), tk.Foreground(ink), tk.Bordercolor(rule), tk.Focuscolor(green))
	tk.StyleConfigure("TEntry", tk.Padding(gap+2), tk.Fieldbackground("white"))
	tk.StyleMap("TEntry", tk.Bordercolor, "focus", green)
	tk.StyleConfigure("TCombobox", tk.Padding(gap+2), tk.Fieldbackground("white"))
	tk.StyleMap("TCombobox", tk.Bordercolor, "focus", green)
	tk.StyleConfigure("TButton", tk.Padding(fmt.Sprintf("%d %d", gap*2, gap)), tk.Background("#e5eee8"),
		tk.Foreground(green), tk.Bordercolor(rule), tk.Lightcolor("#e5eee8"), tk.Darkcolor("#e5eee8"))
	tk.StyleMap("TButton", tk.Background, "disabled", "#f0f1ee", "pressed", "#c5e1d3", "active", "#d4e6dc",
		tk.Foreground, "disabled", "#74827a", tk.Bordercolor, "focus", green)
	tk.StyleConfigure("Accent.TButton", tk.Background(green), tk.Foreground("white"),
		tk.Bordercolor(green), tk.Lightcolor(green), tk.Darkcolor(green), tk.Focuscolor("white"))
	tk.StyleMap("Accent.TButton", tk.Background, "disabled", "#dae2dd", "pressed", "#093628", "active", "#104b3a",
		tk.Foreground, "disabled", muted, "active", "white")
	tk.StyleConfigure("TCheckbutton", tk.Indicatorcolor("white"))
	tk.StyleMap("TCheckbutton", tk.Background, "active", "#e5eee8", tk.Indicatorcolor, "selected", "#addcc5")
	tk.StyleConfigure("Horizontal.TProgressbar", tk.Background(green), tk.Troughcolor("#e5eee8"),
		tk.Lightcolor(green), tk.Darkcolor(green), tk.Bordercolor(rule))
	return gap, formWidth
}

func newDesktop() *desktop {
	gap, width := desktopStyle()
	tk.App.WmTitle("Booksing " + version)
	tk.App.IconPhoto(tk.NewPhoto(tk.Data(bookIcon)))
	d := &desktop{lang: "es", recent: loadFolders(), updates: make(chan progress, 1), done: make(chan desktopResult, 1)}
	frame := tk.TFrame(tk.Padding(4 * gap))
	tk.Pack(frame, tk.Fill("both"), tk.Expand(true))
	tk.GridColumnConfigure(frame, 0, tk.Weight(1))
	place := func(w tk.Widget, row, col, span int, sticky string, pad int) {
		tk.Grid(w, tk.Row(row), tk.Column(col), tk.Columnspan(span), tk.Sticky(sticky), tk.Pady(pad))
	}
	translate := func(w *tk.Window, es, en string) {
		d.translations = append(d.translations, func(lang uiLanguage) { w.Configure(tk.Txt(lang.text(es, en))) })
	}
	place(frame.TLabel(tk.Txt("Booksing"), tk.Font("TkDefaultFont", 20, "bold"), tk.Foreground(green)), 0, 0, 1, "w", 0)
	tk.GridColumnConfigure(frame, 0, tk.Minsize(width-18*gap))
	// The folder picker and options occupy the same space. Toggling never
	// recenters the window or moves the action buttons out of reach.
	stack := frame.TNotebook(tk.Style("Pages.TNotebook"), tk.Takefocus(false))
	tk.StyleLayout("Pages.TNotebook.Tab", "null")
	tk.StyleConfigure("Pages.TNotebook", tk.Borderwidth(0), tk.Padding(0),
		tk.Bordercolor(paper), tk.Lightcolor(paper), tk.Darkcolor(paper))
	place(stack, 1, 0, 2, "nsew", 2*gap)
	form, menu := stack.TFrame(), stack.TFrame()
	tk.GridColumnConfigure(form, 0, tk.Weight(1))
	tk.GridColumnConfigure(menu, 1, tk.Weight(1))
	stack.Add(form, tk.Sticky("nsew"))
	stack.Add(menu, tk.Sticky("nsew"))
	d.optionsButton = frame.TButton(tk.Command(func() {
		d.optionsOpen = !d.optionsOpen
		if d.optionsOpen {
			stack.Select(menu.Window)
		} else {
			stack.Select(form.Window)
		}
		d.optionsLabel()
	}))
	place(d.optionsButton, 0, 1, 1, "e", 0)
	group := func(row int, es, en string) {
		label := menu.TLabel(tk.Font("TkDefaultFont", 10, "bold"), tk.Foreground(green))
		translate(label.Window, es, en)
		tk.Grid(label, tk.Row(row), tk.Column(0), tk.Sticky("w"), tk.Padx(fmt.Sprintf("0 %d", 3*gap)), tk.Pady(gap))
	}
	group(0, "Idioma", "Language")
	group(1, "Biblioteca", "Library")
	group(2, "Contenido", "Content")
	group(3, "Búsqueda", "Search")
	group(5, "Actualizaciones", "Updates")
	group(6, "Mantenimiento", "Maintenance")
	d.toggle = menu.TButton(tk.Command(func() {
		if d.lang == "es" {
			d.lang = "en"
		} else {
			d.lang = "es"
		}
		d.translate()
	}))
	translate(d.toggle.Window, "English", "Español")
	place(d.toggle, 0, 1, 1, "w", gap)
	subtitle := form.TLabel(tk.Foreground(muted), tk.Wraplength(width))
	translate(subtitle.Window, "Crea una biblioteca sin mover ni copiar los originales.", "Build an offline library while keeping your originals in place.")
	place(subtitle, 0, 0, 2, "w", gap)

	folder := func(row int, es, en string, existing bool, recent []string) *tk.TComboboxWidget {
		label := form.TLabel(tk.Font("TkDefaultFont", 10, "bold"))
		translate(label.Window, es, en)
		place(label, row, 0, 2, "w", gap)
		entry := form.TCombobox(tk.Width(28), tk.Textvariable(""), tk.Values(recent))
		if len(recent) > 0 {
			entry.Current(0)
		}
		tk.Bind(entry, "<<ComboboxSelected>>", tk.Command(d.rememberFolders))
		tk.Grid(entry, tk.Row(row+1), tk.Column(0), tk.Sticky("ew"), tk.Padx("0 10"))
		button := form.TButton(tk.Command(func() {
			opts := []tk.Opt{tk.Title(d.lang.text(es, en)), tk.Mustexist(existing), tk.Parent(tk.App)}
			if dir := entry.Textvariable(); dir != "" {
				opts = append(opts, tk.Initialdir(dir))
			}
			if dir := tk.ChooseDirectory(opts...); dir != "" {
				entry.Configure(tk.Textvariable(filepath.FromSlash(dir)))
				d.rememberFolders()
			}
		}))
		translate(button.Window, "Elegir…", "Browse…")
		place(button, row+1, 1, 1, "ew", gap)
		d.controls = append(d.controls, entry.Window, button.Window)
		return entry
	}
	d.input = folder(2, "Carpeta de entrada", "Input folder", true, d.recent.Inputs)
	d.output = folder(4, "Carpeta de salida", "Output folder", false, d.recent.Outputs)
	help := form.TLabel(tk.Wraplength(width), tk.Foreground(muted))
	translate(help.Window, "Elige una carpeta vacía o un catálogo de Booksing. El catálogo incluye texto de PDF, Word y Excel. Mantenlo privado y conserva los originales.", "Use an empty folder or an existing Booksing catalog. The catalog includes PDF, Word and Excel text. Keep it private and keep the originals available.")
	place(help, 6, 0, 2, "w", gap*2)
	d.libraryName = menu.TEntry(tk.Textvariable(""))
	d.translations = append(d.translations, func(lang uiLanguage) {
		d.libraryName.Configure(tk.Placeholder(lang.text("Nombre de la biblioteca", "Library name")))
	})
	place(d.libraryName, 1, 1, 1, "ew", gap)
	d.readers = tk.Variable("0")
	read := menu.TCheckbutton(d.readers)
	translate(read.Window, "Guardar texto EPUB e imágenes de cómics", "Save EPUB text and comic images")
	place(read, 2, 1, 1, "w", gap)
	automatic := menu.TLabel(tk.Foreground(muted))
	translate(automatic.Window, "Se indexa el texto de PDF, Word y Excel", "PDF, Word and Excel text is indexed automatically")
	place(automatic, 3, 1, 1, "w", gap)
	d.ocr = tk.Variable("0")
	d.scans = menu.TCheckbutton(d.ocr, tk.Command(d.optionsLabel))
	translate(d.scans.Window, "OCR local para PDF escaneados (requiere Tesseract)", "Local OCR for scanned PDFs (requires Tesseract)")
	place(d.scans, 4, 1, 1, "w", gap)
	d.controls = append(d.controls, d.optionsButton.Window, d.scans.Window)
	d.desktopUpdates = newDesktopUpdates()
	d.updateButton = menu.TCheckbutton(d.autoUpdate, tk.Command(d.toggleUpdates))
	translate(d.updateButton.Window, "Buscar actualizaciones en GitHub al iniciar", "Check GitHub for updates at startup")
	place(d.updateButton, 5, 1, 1, "w", gap)
	d.bar = frame.TProgressbar(tk.Mode("determinate"), tk.Maximum(100))
	place(d.bar, 8, 0, 2, "ew", gap)
	d.status = frame.TLabel(tk.Wraplength(width), tk.Justify("left"), tk.Foreground(muted))
	place(d.status, 9, 0, 2, "ew", gap)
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
	place(tools, 6, 1, 1, "ew", gap)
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
		d.rememberFolders()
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
	d.status.Configure(tk.Txt("EPUB   ·   PDF   ·   CBZ   ·   CBR   ·   DOCX   ·   XLS   ·   XLSX   ·   XLSM"))
}

func (d *desktop) optionsLabel() {
	label := d.lang.text("Opciones", "Options")
	if d.optionsOpen {
		label = d.lang.text("‹ Carpetas", "‹ Folders")
	} else {
		if d.ocr.Get() == "1" {
			label += " · OCR"
		}
		label += " ›"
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
		ocr:     d.ocr.Get() == "1",
		readers: d.readers.Get() == "1", lang: d.lang, audit: audit, repair: repair}
	if strings.TrimSpace(opt.input) == "" || strings.TrimSpace(opt.output) == "" {
		d.status.Configure(tk.Txt(d.lang.text("Elige las dos carpetas para continuar.", "Choose both folders to continue.")))
		return
	}
	d.rememberFolders()
	d.resultDir = ""
	d.busy(true)
	d.bar.Configure(tk.Mode("indeterminate"))
	d.bar.Start()
	stage := d.lang.text("Buscando archivos…", "Scanning folders…")
	if audit || repair {
		stage = d.lang.text("Verificando archivos…", "Verifying files…")
	}
	d.status.Configure(tk.Foreground(muted), tk.Txt(stage))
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
		if result.installed {
			d.installed = true
			d.bar.Configure(tk.Value(100))
			if err := d.restart(d.updater); err != nil {
				d.status.Configure(tk.Foreground("#9c3827"), tk.Txt(d.lang.text(
					"Actualización instalada. No se pudo reiniciar Booksing. Cierra y vuelve a abrir la aplicación.",
					"Update installed. Booksing could not restart. Close and reopen the app.")))
				d.busy(false)
			}
			return
		}
		if result.err != nil {
			d.bar.Configure(tk.Value(0))
			result.message = d.lang.text("No se pudo completar la operación. ", "Could not finish. ") + result.err.Error()
		} else {
			d.resultDir = d.output.Textvariable()
			d.bar.Configure(tk.Value(100))
		}
		color := green
		if result.err != nil {
			color = "#9c3827"
		}
		d.status.Configure(tk.Foreground(color), tk.Txt(visibleText(result.message)))
		d.busy(false)
	default:
		select {
		case p := <-d.updates:
			text := fmt.Sprintf(d.lang.text("Archivos revisados %d · %s", "Files checked %d · %s"), p.current, p.label)
			if p.total > 0 && p.current == 0 {
				text = d.lang.text("Generando portadas y páginas…", "Building covers and pages…")
			} else if p.total > 0 {
				d.bar.Stop()
				d.bar.Configure(tk.Mode("determinate"), tk.Value(100*p.current/p.total))
				text = fmt.Sprintf(d.lang.text("Generando páginas %d/%d · %s", "Building pages %d/%d · %s"), p.current, p.total, p.label)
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
