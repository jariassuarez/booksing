package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	tk "modernc.org/tk9.0"
)

const recoveryDir = ".booksing-trash"

type fileAction struct {
	Action, Name, Hash string
	reply              chan string
}

// Only the tab launched by the desktop receives the ephemeral capability.
// Never put it in the generated catalog or accept a root from the browser.
type fileSession struct {
	server                         *http.Server
	token, input, output, launcher string
	requests                       chan fileAction
}

func (s *fileSession) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.server.Addr || r.Header.Get("Origin") != "null" || r.URL.Path != "/"+s.token || r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "null")
	w.Header().Set("Cache-Control", "no-store")
	var a fileAction
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&a) != nil || (a.Action != "folder" && a.Action != "trash") || !filepath.IsLocal(a.Name) || filepath.Clean(a.Name) != a.Name || len(a.Hash) != 64 {
		http.Error(w, "Invalid request", 400)
		return
	}
	a.reply = make(chan string, 1)
	select {
	case s.requests <- a:
	default:
		http.Error(w, "Busy", 409)
		return
	}
	select {
	case message := <-a.reply:
		if message != "" {
			http.Error(w, message, 409)
		}
	case <-r.Context().Done():
	}
}

func (d *desktop) closeFiles() {
	if d.files != nil {
		d.files.server.Close()
		if d.files.launcher != "" {
			os.Remove(d.files.launcher)
		}
		d.files = nil
	}
}

func (d *desktop) manageFiles() {
	d.closeFiles()
	tr := d.lang.text
	input, output := d.input.Textvariable(), d.output.Textvariable()
	page, err := filepath.Abs(filepath.Join(output, "manage.html"))
	if err == nil {
		_, err = os.Stat(page)
	}
	if input == "" || output == "" || err != nil {
		d.status.Configure(tk.Txt(tr("Elige las dos carpetas y genera la biblioteca primero.", "Choose both folders and generate the library first.")))
		return
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err == nil {
		s := &fileSession{token: rand.Text(), input: input, output: output, requests: make(chan fileAction, 1)}
		s.server = &http.Server{Addr: listener.Addr().String(), Handler: s, ReadTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
		d.files = s
		go s.server.Serve(listener)
		port := listener.Addr().(*net.TCPAddr).Port
		err = s.launch(fmt.Sprintf("%s#desktop=%d/%s", originalURL(page), port, s.token))
	}
	if err != nil {
		d.closeFiles()
		d.status.Configure(tk.Txt(visibleText(err.Error())))
	}
}

// Some desktop URL handlers discard fragments when opening file URLs.
// A private launcher lets the browser perform the navigation itself.
func (s *fileSession) launch(address string) error {
	f, err := os.CreateTemp("", "booksing-*.html")
	if err != nil {
		return err
	}
	s.launcher = f.Name()
	target, err := json.Marshal(address)
	if err == nil {
		_, err = fmt.Fprintf(f, `<!doctype html><meta charset="utf-8"><title>Booksing</title><script>location.replace(%s)</script>`, target)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return openBrowser(s.launcher)
}

func (d *desktop) pollFiles() {
	s := d.files
	if s == nil {
		return
	}
	if s.input != d.input.Textvariable() || s.output != d.output.Textvariable() {
		d.closeFiles()
		return
	}
	select {
	case a := <-s.requests:
		tr := d.lang.text
		d.busy(true)
		if a.Action == "trash" {
			path := filepath.Join(s.input, a.Name)
			msg := tr("¿Mover solo este archivo a la papelera de Booksing?", "Move only this file to the Booksing trash?") + "\n\n" + fmt.Sprintf("%q", path) + "\n\n" + tr("Se podrá recuperar en", "Recover it from") + " " + filepath.Join(filepath.Dir(path), recoveryDir)
			if tk.MessageBox(tk.Parent(tk.App), tk.Type("yesno"), tk.Default("no"), tk.Icon("warning"), tk.Title("Booksing"), tk.Msg(msg)) != "yes" {
				d.busy(false)
				a.reply <- tr("Operación cancelada.", "Cancelled.")
				return
			}
		}
		d.status.Configure(tk.Txt(tr("Comprobando archivo…", "Checking file…")))
		lang := d.lang
		go func() {
			err := a.perform(s.input, s.output, lang, openBrowser)
			msg := ""
			if err != nil {
				msg = visibleText(err.Error())
			}
			a.reply <- msg
			d.done <- desktopResult{err: err, message: tr("Operación completada.", "Done.")}
		}()
	default:
	}
}

func (a fileAction) perform(input, output string, lang uiLanguage, open func(string) error) error {
	input, err := resolveFolder(input)
	if err != nil {
		return err
	}
	output, err = resolveFolder(output)
	if err != nil {
		return err
	}
	invalid := errors.New(lang.text("El archivo o la biblioteca ha cambiado. Vuelve a generar el HTML.", "File or library changed. Generate the HTML again."))
	if within(input, output) || within(output, input) || !filepath.IsLocal(a.Name) || filepath.Clean(a.Name) != a.Name || contentTypes[formatOf(a.Name)] == "" {
		return invalid
	}
	root, err := os.OpenRoot(output)
	if err != nil {
		return err
	}
	defer root.Close()
	c := catalog{root: root, options: options{input: input, output: output, lang: lang}, out: io.Discard}
	defer c.discardPending()
	if !regular(root, catalogManifest, -1) {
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
	if err != nil || !before.Mode().IsRegular() || stamp(before) != rec.File {
		return invalid
	}
	digest, err := fileDigest(parent, name)
	if err != nil || digest != a.Hash {
		return invalid
	}
	// Stage all page changes before touching the selected original.
	var moved string
	c.beforePublish = func() error {
		if err := parent.Mkdir(recoveryDir, 0700); err != nil && !os.IsExist(err) {
			return err
		}
		info, err := parent.Lstat(recoveryDir)
		if err != nil || !info.IsDir() {
			return invalid
		}
		slot := filepath.Join(recoveryDir, rand.Text())
		if err = parent.Mkdir(slot, 0700); err != nil {
			return err
		}
		after, err := parent.Lstat(name)
		if err != nil || !os.SameFile(before, after) || stamp(after) != rec.File {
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
		return fmt.Errorf(lang.text("Archivo movido a %q. Error al publicar el catálogo. Vuelve a generar el HTML. %w", "File moved to %q. Catalog publication failed. Generate the HTML again. %w"), moved, err)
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
