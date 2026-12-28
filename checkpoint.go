package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const checkpoint = ".booksing-scan.json"

type fileStamp struct {
	Size     int64
	Modified int64
}

func stamp(info fs.FileInfo) fileStamp {
	return fileStamp{Size: info.Size(), Modified: info.ModTime().UnixNano()}
}

// A receipt with no output path represents a size or language exclusion.
type receipt struct {
	Reason string `json:",omitempty"`
	File   fileStamp
	Hash   string `json:",omitempty"`
	Path   string `json:",omitempty"`
	Cover  string `json:",omitempty"`
	Failed string `json:",omitempty"`
}

// Older indexes recorded PDFs without attempting a cover. A failed render
// has a reason and should not be retried on every unchanged scan.
func (r receipt) needsPDFCover() bool {
	return r.Hash != "" && r.Cover == "" && r.Reason == "" && strings.EqualFold(filepath.Ext(r.Path), ".pdf")
}

type scanState struct {
	Version int
	Scope   string
	Files   map[string]receipt
}

// Changing the destination, filters or index generation invalidates receipts.
// Never persist the server address, access key or webhook URL in the checkpoint.
func (im *importer) loadState(created time.Time) error {
	c := im.cfg
	scope := fmt.Sprintf("%q %q %q %q %q %q %q %d %q", c.ImportDir, c.BookDir, c.FailDir,
		c.MeiliAddress, c.MeiliIndex, created.UTC().String(), c.AcceptedLanguages, c.MaxSize, c.Timezone)
	im.state = scanState{Version: 1, Scope: fmt.Sprintf("%x", sha256.Sum256([]byte(scope)))}
	info, err := im.library.Lstat(checkpoint)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", checkpoint)
	}
	data, err := im.library.ReadFile(checkpoint)
	if err != nil {
		return err
	}
	var saved scanState
	if err := json.Unmarshal(data, &saved); err != nil || saved.Version != im.state.Version || saved.Scope == "" {
		return fmt.Errorf("unrecognized %s, move it aside to rebuild the checkpoint", checkpoint)
	}
	if saved.Scope == im.state.Scope {
		im.state.Files = saved.Files
	}
	return nil
}

func (im *importer) present(r receipt) bool {
	if r.needsPDFCover() {
		return false
	}
	if im.linkOriginals {
		// Standalone generation validates shared artifacts once per digest.
		return true
	}
	if r.Failed != "" {
		return regular(im.failed, r.Failed, r.File.Size)
	}
	if r.Path == "" {
		return true
	}
	return regular(im.library, r.Path, r.File.Size) && (r.Cover == "" || regular(im.library, r.Cover, -1))
}

func regular(root *os.Root, path string, size int64) bool {
	info, err := root.Lstat(path)
	return err == nil && info.Mode().IsRegular() && (size < 0 || info.Size() == size)
}

func (im *importer) saveState() error {
	data, err := json.Marshal(im.state)
	if err != nil {
		return err
	}
	tmp, _, err := stage(im.library, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	defer im.library.Remove(tmp)
	// The importer owns only this one replaceable file in the library.
	return im.library.Rename(tmp, checkpoint)
}
