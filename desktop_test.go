package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tk "modernc.org/tk9.0"
)

// Run on a real or virtual display. The default test suite stays headless.
func TestDesktop(t *testing.T) {
	if os.Getenv("BOOKSING_TEST_GUI") != "1" {
		t.Skip("set BOOKSING_TEST_GUI=1 to test on a display")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := newDesktop()
	defer tk.Destroy(tk.App)
	_, err := tk.NewTicker(20*time.Millisecond, d.poll)
	check(t, err)
	tk.Update()
	if d.start.Txt() != "Generar HTML" || d.readers.Get() != "1" {
		t.Fatal(d.start.Txt(), d.readers.Get())
	}
	d.start.Invoke()
	if d.running || !strings.Contains(d.status.Txt(), "carpetas") {
		t.Fatal(d.status.Txt())
	}
	d.toggle.Invoke()
	if d.start.Txt() != "Generate HTML" {
		t.Fatal(d.start.Txt())
	}
	input := t.TempDir()
	output := filepath.Join(t.TempDir(), "Mi colección")
	check(t, os.WriteFile(filepath.Join(input, "un libro.pdf"), makePDF("Book"), 0444))
	d.input.Configure(tk.Textvariable(input))
	d.output.Configure(tk.Textvariable(output))
	runButton := func(button *tk.TButtonWidget, success bool) {
		t.Helper()
		button.Invoke()
		until := time.Now().Add(10 * time.Second)
		for d.running && time.Now().Before(until) {
			tk.Update()
			time.Sleep(time.Millisecond)
		}
		if d.running || (d.resultDir == output) != success || (d.open.State() == "disabled") == success {
			t.Fatal(d.status.Txt(), d.resultDir)
		}
	}
	runButton(d.start, true)
	assertPage := func(name, want string) {
		t.Helper()
		if !strings.Contains(string(readFile(t, filepath.Join(output, name))), want) {
			t.Errorf("%s missing %q", name, want)
		}
	}
	assertPage("index.html", "My library")
	assertPage("index.html", `href="authors.html">Authors`)
	assertPage("authors.html", "Sam Example")
	d.toggle.Invoke()
	runButton(d.start, true)
	assertPage("index.html", "Mi biblioteca")
	assertPage("authors.html", `aria-current="page">Autores`)
	assertPage("report.html", "Indexado")
	check(t, os.WriteFile(filepath.Join(input, "dos.pdf"), makePDF("Second"), 0444))
	runButton(d.start, true)
	assertPage("authors.html", "2 libros")
	if !strings.Contains(d.status.Txt(), "Libros 2") || !strings.Contains(d.status.Txt(), "Reutilizados 1") {
		t.Fatal(d.status.Txt())
	}
	runButton(d.audit, true)
	if !strings.Contains(d.status.Txt(), "sin errores") {
		t.Fatal(d.status.Txt())
	}
	check(t, os.WriteFile(filepath.Join(output, "index.html"), []byte("edited"), 0600))
	runButton(d.audit, false)
	if !strings.Contains(d.status.Txt(), "index.html") {
		t.Fatal(d.status.Txt())
	}
	assertPage("index.html", "edited")
}
