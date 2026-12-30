package main

import (
	"context"
	"fmt"
	"strings"

	tk "modernc.org/tk9.0"
)

func (d *desktop) maintenanceButtons(menu *tk.TFrameWidget, gap int) {
	row := menu.TFrame()
	tk.Grid(row, tk.Row(8), tk.Column(1), tk.Sticky("w"), tk.Pady(gap))
	trash := row.TButton(tk.Command(func() { d.previewFiles(false) }))
	clean := row.TButton(tk.Command(func() { d.previewFiles(true) }))
	d.translations = append(d.translations, func(l uiLanguage) {
		trash.Configure(tk.Txt(l.text("Papelera…", "Trash…")))
		clean.Configure(tk.Txt(l.text("Limpiar biblioteca…", "Clean library…")))
	})
	tk.Pack(trash, clean, tk.Side("left"), tk.Padx("0 6"))
	d.controls = append(d.controls, trash.Window, clean.Window)
}

func (d *desktop) previewFiles(cleanup bool) {
	tr := d.lang.text
	dir := d.input.Textvariable()
	if cleanup {
		dir = d.output.Textvariable()
	}
	if strings.TrimSpace(dir) == "" {
		d.status.Configure(tk.Txt(tr("Elige la carpeta primero.", "Choose the folder first.")))
		return
	}
	d.closeFiles()
	ctx, cancel := context.WithCancel(context.Background())
	d.cancelJob = cancel
	d.busy(true)
	d.bar.Configure(tk.Mode("indeterminate"))
	d.bar.Start()
	d.status.Configure(tk.Txt(tr("Buscando archivos…", "Finding files…")))
	go func() {
		path, err := resolveFolder(dir)
		plan := maintenancePlan{dir: path, cleanup: cleanup}
		if err == nil {
			err = plan.preview(ctx)
		}
		result := desktopResult{err: err, message: tr("Papelera vacía.", "Trash is empty.")}
		if cleanup {
			result.message = tr("No hay archivos obsoletos verificados.", "No verified obsolete files.")
		}
		if len(plan.files) > 0 && err == nil {
			result.message = tr("Revisa los archivos.", "Review the files.")
			result.preview = &plan
		}
		d.done <- result
	}()
}

func displaySize(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	size := float64(n)
	for _, unit := range []string{"KiB", "MiB", "GiB", "TiB"} {
		size /= 1024
		if size < 1024 || unit == "TiB" {
			return fmt.Sprintf("%.2f %s", size, unit)
		}
	}
	return ""
}

func (d *desktop) showFiles(p *maintenancePlan) *tk.ToplevelWidget {
	tr := d.lang.text
	title, action := tr("Papelera de Booksing", "Booksing trash"), tr("Restaurar selección", "Restore selected")
	hint := tr("Elige un archivo. Después de restaurarlo, genera el HTML de nuevo.", "Choose a file. Generate HTML again after restoring it.")
	if p.cleanup {
		title, action = tr("Limpiar biblioteca", "Clean library"), tr("Eliminar archivos listados…", "Remove listed files…")
		hint = tr("Solo archivos generados, verificados y en desuso.", "Only verified generated files no longer used by this catalog.")
	}
	dialog := tk.Toplevel()
	dialog.WmTitle(title)
	tk.WmTransient(dialog, tk.App)
	var total int64
	for _, f := range p.files {
		total += f.info.Size()
	}
	summary := fmt.Sprintf(tr("%d archivos · %s estimados", "%d files · estimated %s"), len(p.files), displaySize(total))
	tk.Pack(dialog.TLabel(tk.Txt(summary), tk.Style("Accent.TLabel")), tk.Pady(8))
	tk.Pack(dialog.TLabel(tk.Txt(hint), tk.Wraplength(520)), tk.Padx(12))
	frame := dialog.TFrame()
	tk.Pack(frame, tk.Fill("both"), tk.Expand(true), tk.Padx(12), tk.Pady(8))
	var x, y *tk.TScrollbarWidget
	list := frame.Listbox(tk.Width(68), tk.Height(13), tk.Exportselection(false), tk.Background(colors.panel), tk.Foreground(colors.ink),
		tk.Yscrollcommand(func(e *tk.Event) { e.ScrollSet(y) }),
		tk.Xscrollcommand(func(e *tk.Event) { e.ScrollSet(x) }))
	y = frame.TScrollbar(tk.Command(func(e *tk.Event) { e.Yview(list) }))
	x = frame.TScrollbar(tk.Orient("horizontal"), tk.Command(func(e *tk.Event) { e.Xview(list) }))
	tk.Pack(x, tk.Side("bottom"), tk.Fill("x"))
	tk.Pack(y, tk.Side("right"), tk.Fill("y"))
	tk.Pack(list, tk.Fill("both"), tk.Expand(true))
	for _, f := range p.files {
		name := f.path
		if !p.cleanup {
			name = f.original + " · " + f.info.ModTime().Format("2006-01-02 15:04") + " · " + f.path
		}
		list.Insert("end", displaySize(f.info.Size())+"   "+visibleText(name))
	}
	list.SelectionSet(0)
	row := dialog.TFrame()
	tk.Pack(row, tk.Pady(10))
	apply := row.TButton(tk.Txt(action), tk.Command(func() {
		index := 0
		question := tr("¿Eliminar definitivamente todos los archivos listados?", "Permanently remove all listed files?") + "\n" + summary
		if !p.cleanup {
			selected := list.Curselection()
			if len(selected) != 1 {
				return
			}
			index = selected[0]
			question = tr("¿Restaurar sin sobrescribir?", "Restore without overwriting?") + "\n" + fmt.Sprintf("%q", p.files[index].original)
		}
		if tk.MessageBox(tk.Type("yesno"), tk.Default("no"), tk.Parent(dialog), tk.Title(title), tk.Msg(question)) != "yes" {
			return
		}
		tk.Destroy(dialog)
		d.busy(true)
		d.bar.Configure(tk.Mode("indeterminate"))
		d.bar.Start()
		d.status.Configure(tk.Txt(action))
		go func() {
			var result desktopResult
			if p.cleanup {
				result.err = p.clean()
				result.message = tr("Limpieza completada.", "Cleanup complete.")
			} else {
				result.err = p.restore(index)
				result.message = tr("Archivo restaurado. Genera el HTML de nuevo.", "File restored. Generate HTML again.")
			}
			d.done <- result
		}()
	}))
	closeButton := row.TButton(tk.Txt(tr("Cancelar", "Cancel")), tk.Command(func() { tk.Destroy(dialog) }))
	tk.Pack(apply, closeButton, tk.Side("left"), tk.Padx(5))
	tk.GrabSet(dialog)
	return dialog
}
