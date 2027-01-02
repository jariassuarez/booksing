package desktop

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/catalog"
	"github.com/jariassuarez/booksing/v12/internal/storage"
	tk "modernc.org/tk9.0"
)

type fileRequest struct {
	catalog.FileAction
	reply chan string
}

// Only the tab launched by the desktop receives the ephemeral capability.
// Never put it in the generated catalog or accept a root from the browser.
type fileSession struct {
	server                         *http.Server
	token, input, output, launcher string
	requests                       chan fileRequest
}

func (s *fileSession) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.server.Addr || r.Header.Get("Origin") != "null" || r.URL.Path != "/"+s.token || r.Method != "POST" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "null")
	w.Header().Set("Cache-Control", "no-store")
	var a fileRequest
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
	tr := d.lang.Text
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
		s := &fileSession{token: rand.Text(), input: input, output: output, requests: make(chan fileRequest, 1)}
		s.server = &http.Server{Addr: listener.Addr().String(), Handler: s, ReadTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
		d.files = s
		go s.server.Serve(listener)
		port := listener.Addr().(*net.TCPAddr).Port
		err = s.launch(fmt.Sprintf("%s#desktop=%d/%s", catalog.OriginalURL(page), port, s.token))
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
		tr := d.lang.Text
		d.busy(true)
		if a.Action == "trash" {
			path := filepath.Join(s.input, a.Name)
			msg := tr("¿Mover solo este archivo a la papelera de Booksing?", "Move only this file to the Booksing trash?") + "\n\n" + fmt.Sprintf("%q", path) + "\n\n" + tr("Se podrá recuperar en", "Recover it from") + " " + filepath.Join(filepath.Dir(path), storage.RecoveryDir)
			if tk.MessageBox(tk.Parent(tk.App), tk.Type("yesno"), tk.Default("no"), tk.Icon("warning"), tk.Title("Booksing"), tk.Msg(msg)) != "yes" {
				d.busy(false)
				a.reply <- tr("Operación cancelada.", "Cancelled.")
				return
			}
		}
		d.status.Configure(tk.Txt(tr("Comprobando archivo…", "Checking file…")))
		lang := d.lang
		go func() {
			err := a.Perform(s.input, s.output, lang, openBrowser)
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
