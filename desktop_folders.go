package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	tk "modernc.org/tk9.0"
)

const recentFolderLimit = 10

// The first entry in each list is the current selection. Restoring paths
// never probes a network drive, creates output folders or starts a scan.
type folderHistory struct {
	Inputs, Outputs []string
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
		len(recent.Inputs) > recentFolderLimit || len(recent.Outputs) > recentFolderLimit {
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
	next := folderHistory{
		Inputs:  recentFolders(d.input.Textvariable(), d.recent.Inputs),
		Outputs: recentFolders(d.output.Textvariable(), d.recent.Outputs),
	}
	if slices.Equal(next.Inputs, d.recent.Inputs) && slices.Equal(next.Outputs, d.recent.Outputs) {
		return
	}
	d.input.Configure(tk.Values(next.Inputs))
	d.output.Configure(tk.Values(next.Outputs))
	if err := next.save(); err != nil {
		d.status.Configure(tk.Txt(d.lang.text("No se pudieron guardar las carpetas recientes.", "Could not save recent folders.")))
		return
	}
	d.recent = next
}
