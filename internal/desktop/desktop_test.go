package desktop

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/catalog"
	"github.com/jariassuarez/booksing/v12/internal/testutil"
	"github.com/jariassuarez/booksing/v12/internal/version"
	tk "modernc.org/tk9.0"
)

// Run on a real or virtual display. The default test suite stays headless.
func TestDesktop(t *testing.T) {
	if os.Getenv("BOOKSING_TEST_GUI") != "1" {
		t.Skip("set BOOKSING_TEST_GUI=1 to test on a display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("AppData", config)
	previous := filepath.Join(config, "Mis libros {a} & [2026]")
	other := filepath.Join(config, "old $drive")
	lastOutput := filepath.Join(config, "Mi colección")
	testutil.Check(t, (folderHistory{Inputs: []string{previous, other}, Outputs: []string{lastOutput}}).save())
	d := newDesktop()
	// Tk locks the UI thread during initialization. Release that lock
	// after destroying the window, before the test goroutine exits.
	defer func() { testutil.Check(t, tk.Finalize()) }()
	defer tk.Destroy(tk.App)
	_, err := tk.NewTicker(20*time.Millisecond, d.poll)
	testutil.Check(t, err)
	tk.Update()
	if d.input.Textvariable() != previous || d.output.Textvariable() != lastOutput {
		t.Fatal("missing last directories", d.input.Textvariable(), d.output.Textvariable())
	}
	d.input.Current(1)
	if d.input.Textvariable() != other {
		t.Fatal("previous folder not available", d.input.Textvariable())
	}
	d.rememberFolders()
	if h := loadFolders(); h.Inputs[0] != other || h.Outputs[0] != lastOutput {
		t.Fatal(h)
	}
	d.input.Configure(tk.Textvariable(""))
	d.output.Configure(tk.Textvariable(""))
	if d.optionsOpen || !strings.Contains(d.optionsButton.Txt(), "Opciones") {
		t.Fatal("expected a collapsed options menu")
	}
	size := func() string { return tk.WinfoWidth(tk.App) + "x" + tk.WinfoHeight(tk.App) }
	closed := size()
	d.optionsButton.Invoke()
	tk.Update()
	if size() != closed {
		t.Fatalf("opening options resized the window from %s to %s", closed, size())
	}
	if !d.optionsOpen || d.ocr.Get() != "0" {
		t.Fatal("opening the menu must leave OCR off")
	}
	d.scans.Invoke()
	if d.ocr.Get() != "1" {
		t.Fatal("OCR was not enabled")
	}
	d.optionsButton.Invoke()
	if d.optionsOpen || !strings.Contains(d.optionsButton.Txt(), "OCR") {
		t.Fatal("show that OCR is active even with options closed")
	}
	d.optionsButton.Invoke()
	d.scans.Invoke()
	if d.ocr.Get() != "0" {
		t.Fatal("OCR was not disabled")
	}
	for _, want := range []string{"dark", "light", ""} {
		d.theme.Invoke()
		tk.Update()
		if d.recent.Theme != want || loadFolders().Theme != want {
			t.Fatal("theme did not persist", want)
		}
	}
	testDesktopUpdates(t, d)
	if d.start.Txt() != "Generar HTML" || d.readers.Get() != "0" || d.libraryName.Textvariable() != "" || d.ocr.Get() != "0" {
		t.Fatal(d.start.Txt(), d.readers.Get())
	}
	d.start.Invoke()
	if d.running || !strings.Contains(d.status.Txt(), "carpetas") {
		t.Fatal(d.status.Txt())
	}
	d.toggle.Invoke()
	if d.start.Txt() != "Generate HTML" || !strings.Contains(d.optionsButton.Txt(), "Folders") {
		t.Fatal(d.start.Txt(), d.optionsButton.Txt())
	}
	d.optionsButton.Invoke()
	if d.optionsOpen || !strings.Contains(d.optionsButton.Txt(), "Options") {
		t.Fatal(d.optionsButton.Txt())
	}
	input := t.TempDir()
	output := filepath.Join(t.TempDir(), "Mi colección")
	testutil.Check(t, os.WriteFile(filepath.Join(input, "un libro.pdf"), testutil.MakePDF("Book"), 0444))
	d.input.Configure(tk.Textvariable(input))
	d.output.Configure(tk.Textvariable(output))
	d.libraryName.Configure(tk.Textvariable("Luz & Mar"))
	runButton := func(button *tk.TButtonWidget, success bool) {
		t.Helper()
		button.Invoke()
		if !d.running || d.libraryName.State() != "disabled" || d.optionsButton.State() != "disabled" {
			t.Fatal("expected the library name to be locked during generation")
		}
		until := time.Now().Add(10 * time.Second)
		for d.running && time.Now().Before(until) {
			tk.Update()
			time.Sleep(time.Millisecond)
		}
		if d.running || d.libraryName.State() == "disabled" || (d.resultDir == output) != success || (d.open.State() == "disabled") == success {
			t.Fatal(d.status.Txt(), d.resultDir)
		}
	}
	d.readers.Set("1")
	d.excluded = []string{"Work"}
	runButton(d.start, true)
	d.output.Configure(tk.Textvariable(lastOutput))
	d.selectOutput()
	if d.readers.Get() != "0" || len(d.excluded) > 0 || d.open.State() == "disabled" {
		t.Fatal("output selection did not restore opening controls")
	}
	d.input.Configure(tk.Textvariable(previous))
	d.output.Configure(tk.Textvariable(output))
	d.recent = loadFolders()
	d.selectOutput()
	if d.input.Textvariable() != input || d.readers.Get() != "1" || d.comics.Get() != "0" || d.ocr.Get() != "0" || d.lang != "en" || len(d.excluded) != 1 || d.excluded[0] != "Work" || d.libraryName.Textvariable() != "Luz & Mar" {
		t.Fatal("missing paired profile", d.recent)
	}
	d.start.Invoke()
	if d.stop.State() == "disabled" {
		t.Fatal("missing cancel action")
	}
	d.stop.Invoke()
	until := time.Now().Add(5 * time.Second)
	for d.running && time.Now().Before(until) {
		tk.Update()
		time.Sleep(time.Millisecond)
	}
	if d.running || d.stop.State() != "disabled" || !strings.Contains(d.status.Txt(), "cancelled") {
		t.Fatal(d.status.Txt())
	}
	if h := loadFolders(); h.Inputs[0] != input || h.Outputs[0] != output {
		t.Fatal(h)
	}
	assertPage := func(name, want string) {
		t.Helper()
		if !strings.Contains(string(testutil.ReadFile(t, filepath.Join(output, name))), want) {
			t.Errorf("%s missing %q", name, want)
		}
	}
	assertPage("index.html", "My library")
	assertPage("index.html", "<title>Library · Luz &amp; Mar</title>")
	assertPage("index.html", "<header><strong>Luz &amp; Mar</strong>")
	testutil.CheckCompactOutput(t, output, false)
	assertPage("index.html", `href="authors.html">Authors`)
	assertPage("authors.html", "Sam Example")
	d.toggle.Invoke()
	runButton(d.start, true)
	assertPage("index.html", "<h1>Biblioteca</h1>")
	assertPage("index.html", `href="pdf-search.html">Buscar en archivos`)
	assertPage("index.html", "<title>Biblioteca · Luz &amp; Mar</title>")
	assertPage("authors.html", `aria-current="page">Autores`)
	assertPage("report.html", "Indexado")
	testutil.Check(t, os.WriteFile(filepath.Join(input, "dos.pdf"), testutil.MakePDF("Second"), 0444))
	d.libraryName.Configure(tk.Textvariable("Otra colección"))
	runButton(d.start, true)
	assertPage("authors.html", "<title>Autores · Otra colección</title>")
	assertPage("authors.html", "2 libros")
	if !strings.Contains(d.status.Txt(), "Libros 2") || !strings.Contains(d.status.Txt(), "Reutilizados 1") {
		t.Fatal(d.status.Txt())
	}
	runButton(d.audit, true)
	if !strings.Contains(d.status.Txt(), "sin errores") {
		t.Fatal(d.status.Txt())
	}
	testutil.Check(t, os.WriteFile(filepath.Join(output, "index.html"), []byte("edited"), 0600))
	runButton(d.audit, false)
	if !strings.Contains(d.status.Txt(), "index.html") {
		t.Fatal(d.status.Txt())
	}
	assertPage("index.html", "edited")
	info, err := os.Stat(filepath.Join(input, "dos.pdf"))
	testutil.Check(t, err)
	for _, cleanup := range []bool{false, true} {
		dialog := d.showFiles(&catalog.MaintenancePlan{Dir: input, Cleanup: cleanup, Files: []catalog.MaintenanceFile{{Path: "dos.pdf", Original: "dos.pdf", Info: info}}})
		tk.Update()
		tk.Destroy(dialog)
	}
}

func testDesktopUpdates(t *testing.T, d *desktop) {
	t.Helper()
	if d.autoUpdate.Get() != "0" || d.check != nil || updatesEnabled() {
		t.Fatal("updates must be opt-in")
	}
	var downloads atomic.Int32
	d.updater = mockUpdate(t, windowsAsset, "verified", &downloads)
	restarts := 0
	d.restart = func(u updater) error {
		restarts++
		if string(testutil.ReadFile(t, u.target)) != "verified" || string(testutil.ReadFile(t, u.target+".previous")) != "current" {
			t.Fatal("restart must follow installation and backup")
		}
		// A launch failure must keep the original GUI usable.
		return os.ErrPermission
	}
	prompts, accept := 0, false
	d.confirm = func(msg string) bool {
		prompts++
		if !strings.Contains(msg, version.Current) || !strings.Contains(msg, "99.10.0") || !strings.Contains(msg, "reiniciar") {
			t.Error(msg)
		}
		return accept
	}
	wait := func() {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for (d.running || d.check != nil) && time.Now().Before(until) {
			tk.Update()
			time.Sleep(time.Millisecond)
		}
		if d.running || d.check != nil {
			t.Fatal("update timed out")
		}
	}
	d.updateButton.Invoke()
	if !updatesEnabled() || d.check == nil {
		t.Fatal("did not save or start update checks")
	}
	d.updateButton.Invoke()
	if updatesEnabled() || d.check != nil || prompts != 0 {
		t.Fatal("disabling did not cancel pending check")
	}
	d.updateButton.Invoke()
	wait()
	if prompts != 1 || downloads.Load() != 0 || restarts != 0 || string(testutil.ReadFile(t, d.updater.target)) != "current" {
		t.Fatal("declining the update must avoid the download")
	}
	accept = true
	// Refuse a conflicting backup without launching the new app.
	testutil.Check(t, os.Mkdir(d.updater.target+".previous", 0700))
	d.checkForUpdates()
	wait()
	if restarts != 0 || d.installed || d.start.State() == "disabled" {
		t.Fatal("failed installation should keep the app open")
	}
	testutil.Check(t, os.Remove(d.updater.target+".previous"))
	d.checkForUpdates()
	wait()
	if !d.installed || prompts != 3 || downloads.Load() != 2 || restarts != 1 || !strings.Contains(d.status.Txt(), "vuelve a abrir") || d.resultDir != "" {
		t.Fatal(d.status.Txt())
	}
	d.updateButton.Invoke()
}
