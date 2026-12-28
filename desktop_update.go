package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	tk "modernc.org/tk9.0"
)

type desktopUpdates struct {
	updater      updater
	autoUpdate   *tk.VariableOpt
	updateButton *tk.TCheckbuttonWidget
	check        <-chan releaseCheck
	cancel       context.CancelFunc
	confirm      func(string) bool
	restart      func(updater) error
	installed    bool
}

type releaseCheck struct {
	update *availableUpdate
	err    error
}

func updatePreference() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "Booksing", "check-for-updates"), nil
}

func updatesEnabled() bool {
	path, err := updatePreference()
	if err != nil {
		return false
	}
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() == 0
}

// An empty marker in the user's configuration directory represents opt-in.
// No preference or network request is needed for a default offline launch.
func saveUpdatePreference(enabled bool) error {
	path, err := updatePreference()
	if err != nil {
		return err
	}
	if enabled == updatesEnabled() {
		return nil
	}
	if !enabled {
		return os.Remove(path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	return file.Close()
}

func newDesktopUpdates() desktopUpdates {
	initial := "0"
	if updatesEnabled() {
		initial = "1"
	}
	return desktopUpdates{
		updater:    desktopUpdater(),
		restart:    restartDesktop,
		autoUpdate: tk.Variable(initial),
		confirm: func(message string) bool {
			return tk.MessageBox(tk.Type("yesno"), tk.Default("no"), tk.Icon("question"),
				tk.Parent(tk.App), tk.Title("Booksing"), tk.Msg(message)) == "yes"
		},
	}
}

// Launch the installed program by its absolute path. In an AppImage the
// inner executable and its extraction directory go away on exit.
func restartCommand(u updater) *exec.Cmd {
	if u.asset == linuxAsset && strings.HasPrefix(filepath.Base(os.Getenv("APPDIR")), "appimage_extracted_") {
		return exec.Command(u.target, "--appimage-extract-and-run")
	}
	return exec.Command(u.target)
}

func restartDesktop(u updater) error {
	cmd := restartCommand(u)
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	tk.Destroy(tk.App)
	return nil
}

func (d *desktop) toggleUpdates() {
	enabled := d.autoUpdate.Get() == "1"
	if err := saveUpdatePreference(enabled); err != nil {
		if enabled {
			d.autoUpdate.Set("0")
		} else {
			d.autoUpdate.Set("1")
		}
		d.status.Configure(tk.Txt(d.lang.text("No se pudo guardar la preferencia.", "Could not save update preference.")))
		return
	}
	d.stopChecking()
	if !enabled {
		d.status.Configure(tk.Txt(d.lang.text("Búsqueda de actualizaciones desactivada.", "Update checks disabled.")))
		return
	}
	if !d.installed {
		d.status.Configure(tk.Txt(d.lang.text("Buscando actualizaciones…", "Checking for updates…")))
		d.checkForUpdates()
	}
}

func (d *desktop) stopChecking() {
	if d.cancel != nil {
		d.cancel()
		d.check, d.cancel = nil, nil
	}
}

func (d *desktop) checkForUpdates() {
	if d.autoUpdate.Get() != "1" || d.check != nil || d.installed {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan releaseCheck, 1)
	d.check, d.cancel = ch, cancel
	u := d.updater
	go func() {
		update, err := u.latest(ctx, version)
		ch <- releaseCheck{update, err}
	}()
}

// Only poll while idle. An update prompt must never interrupt an export.
func (d *desktop) pollUpdate() {
	var result releaseCheck
	select {
	case result = <-d.check:
		d.stopChecking()
	default:
		return
	}
	if result.err != nil || result.update == nil {
		if d.resultDir == "" {
			msg := d.lang.text("Booksing está actualizado.", "Booksing is up to date.")
			if result.err != nil {
				msg = d.lang.text("No se pudieron comprobar las actualizaciones en GitHub.", "Could not check for updates on GitHub.")
			}
			d.status.Configure(tk.Txt(msg))
		}
		return
	}
	update := result.update
	next := strings.TrimPrefix(update.tag, "v")
	msg := d.lang.text("Booksing %s está disponible en GitHub. Tienes la versión %s. ¿Descargar la actualización y reiniciar Booksing?",
		"Booksing %s is available on GitHub. You have %s. Download the update and restart Booksing?")
	if d.updater.target == "" {
		msg = d.lang.text("Booksing %s está disponible. Tienes la versión %s. ¿Abrir la página de descarga?",
			"Booksing %s is available. You have %s. Open the download page?")
	}
	if !d.confirm(fmt.Sprintf(msg, next, version)) {
		d.status.Configure(tk.Txt(d.lang.text("Actualización pospuesta.", "Update postponed.")))
		return
	}
	if d.updater.target == "" {
		address := releasesURL + "/tag/" + update.tag
		if err := openBrowser(address); err != nil {
			d.status.Configure(tk.Txt(address))
		}
		return
	}
	d.busy(true)
	d.bar.Configure(tk.Mode("indeterminate"))
	d.bar.Start()
	d.status.Configure(tk.Txt(d.lang.text("Descargando y verificando Booksing…", "Downloading and verifying Booksing…")))
	u := d.updater
	go func() {
		err := u.install(update)
		d.done <- desktopResult{installed: err == nil, err: err}
	}()
}
