package desktop

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/catalog"
	tk "modernc.org/tk9.0"
)

const recentFolderLimit = 10

// The first entry in each list is the current selection. Restoring paths
// never probes a network drive, creates output folders or starts a scan.
type folderHistory struct {
	Theme           string `json:",omitempty"`
	Inputs, Outputs []string
	Profiles        []libraryProfile `json:",omitempty"`
}

func desktopPreference(name string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Booksing", name), nil
}

func loadFolders() folderHistory {
	path, err := desktopPreference("folders.json")
	if err != nil {
		return folderHistory{}
	}
	f, err := os.Open(path)
	if err != nil {
		return folderHistory{}
	}
	defer f.Close()
	var recent folderHistory
	if json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&recent) != nil ||
		len(recent.Inputs) > recentFolderLimit || len(recent.Outputs) > recentFolderLimit || len(recent.Profiles) > recentFolderLimit {
		return folderHistory{}
	}
	return recent
}

func recentFolders(current string, prior []string) []string {
	if strings.TrimSpace(current) == "" {
		return prior
	}
	path, err := filepath.Abs(current)
	if err != nil {
		return prior
	}
	list := []string{path}
	for _, prev := range prior {
		if prev != path && (runtime.GOOS != "windows" || !strings.EqualFold(prev, path)) {
			list = append(list, prev)
			if len(list) == recentFolderLimit {
				break
			}
		}
	}
	return list
}

func (h folderHistory) save() error {
	path, err := desktopPreference("folders.json")
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "folders-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(h); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (d *desktop) rememberFolders() {
	d.resultDir = d.output.Textvariable()
	next := folderHistory{
		Theme:    d.recent.Theme,
		Inputs:   recentFolders(d.input.Textvariable(), d.recent.Inputs),
		Outputs:  recentFolders(d.output.Textvariable(), d.recent.Outputs),
		Profiles: d.recent.Profiles,
	}
	if slices.Equal(next.Inputs, d.recent.Inputs) && slices.Equal(next.Outputs, d.recent.Outputs) {
		return
	}
	d.input.Configure(tk.Values(next.Inputs))
	d.output.Configure(tk.Values(next.Outputs))
	if err := next.save(); err != nil {
		d.status.Configure(tk.Txt(d.lang.Text("No se pudieron guardar las carpetas recientes.", "Could not save recent folders.")))
		return
	}
	d.recent = next
}

// A successful export pairs its input and preferences with its output.
// Choosing the same output again does not need to touch a network drive.
type libraryProfile struct {
	Input, Output, Name string
	Language            catalog.Language
	EPUB, Comics        bool
	Excluded            []string
}

func (d *desktop) saveProfile() {
	in, err := filepath.Abs(d.input.Textvariable())
	if err != nil {
		return
	}
	out, err := filepath.Abs(d.output.Textvariable())
	if err != nil {
		return
	}
	saved := libraryProfile{in, out, d.libraryName.Textvariable(), d.lang, d.readers.Get() == "1", d.comics.Get() == "1", slices.Clone(d.excluded)}
	profiles := []libraryProfile{saved}
	for _, old := range d.recent.Profiles {
		if !sameOutput(out, old.Output) && len(profiles) < recentFolderLimit {
			profiles = append(profiles, old)
		}
	}
	d.recent.Profiles = profiles
	if err := d.recent.save(); err != nil {
		d.status.Configure(tk.Txt(d.lang.Text("No se pudo guardar el perfil.", "Could not save library profile.")))
	}
}

func sameOutput(a, b string) bool {
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

func (d *desktop) selectOutput() {
	d.resultDir = d.output.Textvariable()
	d.excluded = nil
	d.readers.Set("0")
	d.comics.Set("0")
	d.ocr.Set("0")
	d.libraryName.Configure(tk.Textvariable(""))
	for _, profile := range d.recent.Profiles {
		if !sameOutput(profile.Output, d.resultDir) {
			continue
		}
		d.input.Configure(tk.Textvariable(profile.Input))
		d.libraryName.Configure(tk.Textvariable(profile.Name))
		d.lang = profile.Language
		if profile.EPUB {
			d.readers.Set("1")
		}
		if profile.Comics {
			d.comics.Set("1")
		}
		d.excluded = slices.Clone(profile.Excluded)
		break
	}
	d.translate()
	d.busy(false)
}

func (d *desktop) editExclusions() {
	input := d.input.Textvariable()
	if strings.TrimSpace(input) == "" {
		d.status.Configure(tk.Txt(d.lang.Text("Elige la carpeta de entrada.", "Choose the input folder.")))
		return
	}
	dialog := tk.Toplevel()
	dialog.WmTitle(d.lang.Text("Excluir carpetas", "Exclude folders"))
	tk.WmTransient(dialog, tk.App)
	tk.Pack(dialog.TLabel(tk.Txt(d.lang.Text("Una subcarpeta relativa por línea. Borra la línea para incluirla.", "One relative folder per line. Delete a line to include it."))), tk.Padx(12), tk.Pady(10))
	list := dialog.Text(tk.Background(colors.panel), tk.Foreground(colors.ink), tk.Insertbackground(colors.ink), tk.Width(58), tk.Height(9), tk.Wrap("none"))
	list.Insert("end", strings.Join(d.excluded, "\n"))
	tk.Pack(list, tk.Fill("both"), tk.Expand(true), tk.Padx(12))
	warning := dialog.TLabel(tk.Style("Error.TLabel"))
	tk.Pack(warning)
	buttons := dialog.TFrame()
	tk.Pack(buttons, tk.Pady(8))
	add := buttons.TButton(tk.Txt(d.lang.Text("Añadir…", "Add…")), tk.Command(func() {
		folder := tk.ChooseDirectory(tk.Parent(dialog), tk.Initialdir(input), tk.Mustexist(true))
		if folder == "" {
			return
		}
		root, err := filepath.Abs(input)
		if err != nil {
			warning.Configure(tk.Txt(err.Error()))
			return
		}
		rel, err := filepath.Rel(root, filepath.FromSlash(folder))
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			warning.Configure(tk.Txt(d.lang.Text("Elige una subcarpeta de entrada.", "Choose a subfolder of the input folder.")))
			return
		}
		if list.Text() != "" {
			list.Insert("end", "\n")
		}
		list.Insert("end", rel)
	}))
	save := buttons.TButton(tk.Txt(d.lang.Text("Aceptar", "OK")), tk.Command(func() {
		var excluded []string
		for _, name := range strings.Split(list.Text(), "\n") {
			if name == "" {
				continue
			}
			name = filepath.Clean(name)
			if !filepath.IsLocal(name) || name == "." {
				warning.Configure(tk.Txt(fmt.Sprintf(d.lang.Text("Ruta no válida %q", "Invalid path %q"), name)))
				return
			}
			if !slices.Contains(excluded, name) {
				excluded = append(excluded, name)
			}
		}
		d.excluded = excluded
		d.optionsLabel()
		tk.Destroy(dialog)
	}))
	tk.Pack(add, save, tk.Side("left"), tk.Padx(4))
	tk.GrabSet(dialog)
}

func (d *desktop) showIssues(report string) {
	dialog := tk.Toplevel()
	dialog.WmTitle(d.lang.Text("Informe de integridad", "Integrity report"))
	var scroll *tk.TScrollbarWidget
	listing := dialog.Text(tk.Background(colors.panel), tk.Foreground(colors.ink), tk.Insertbackground(colors.ink), tk.Width(80), tk.Height(20), tk.Wrap("word"), tk.Yscrollcommand(func(e *tk.Event) { e.ScrollSet(scroll) }))
	scroll = dialog.TScrollbar(tk.Command(func(e *tk.Event) { e.Yview(listing) }))
	tk.Pack(scroll, tk.Side("right"), tk.Fill("y"))
	tk.Pack(listing, tk.Fill("both"), tk.Expand(true))
	listing.Insert("end", report)
	listing.Configure(tk.State("disabled"))
}
