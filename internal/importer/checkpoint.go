package importer

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/storage"
)

const checkpoint = ".booksing-scan.json"

// A receipt with no output path represents a size or language exclusion.
type Receipt struct {
	Reason string `json:",omitempty"`
	File   storage.FileStamp
	Hash   string `json:",omitempty"`
	Path   string `json:",omitempty"`
	Cover  string `json:",omitempty"`
	Failed string `json:",omitempty"`
}

// Older indexes recorded PDFs without attempting a cover. A failed render
// has a reason and should not be retried on every unchanged scan.
func (r Receipt) needsPDFCover() bool {
	return r.Hash != "" && r.Cover == "" && r.Reason == "" && strings.EqualFold(filepath.Ext(r.Path), ".pdf")
}

type scanState struct {
	Version int
	Scope   string
	Files   map[string]Receipt
}

// Reuse seeds a linked scan with receipts verified against the catalog.
func (im *Scanner) Reuse(files map[string]Receipt) {
	im.state.Files = files
}

func (im *Scanner) Receipt(path string) Receipt {
	return im.state.Files[path]
}

// Changing the destination, filters or index generation invalidates receipts.
// Never persist the server address, access key or webhook URL in the checkpoint.
func (im *Scanner) LoadState(created time.Time) error {
	c := im.Config
	scope := fmt.Sprintf("%q %q %q %q %q %q %q %d %q", c.ImportDir, c.BookDir, c.FailDir,
		c.MeiliAddress, c.MeiliIndex, created.UTC().String(), c.AcceptedLanguages, c.MaxSize, c.Timezone)
	im.state = scanState{Version: 1, Scope: fmt.Sprintf("%x", sha256.Sum256([]byte(scope)))}
	info, err := im.Library.Lstat(checkpoint)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s must be a regular file", checkpoint)
	}
	data, err := im.Library.ReadFile(checkpoint)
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

func (im *Scanner) present(r Receipt) bool {
	if r.needsPDFCover() {
		return false
	}
	if im.LinkOriginals {
		// Standalone generation validates shared artifacts once per digest.
		return true
	}
	if r.Failed != "" {
		return storage.Regular(im.Failed, r.Failed, r.File.Size)
	}
	if r.Path == "" {
		return true
	}
	return storage.Regular(im.Library, r.Path, r.File.Size) && (r.Cover == "" || storage.Regular(im.Library, r.Cover, -1))
}

func (im *Scanner) saveState() error {
	data, err := json.Marshal(im.state)
	if err != nil {
		return err
	}
	tmp, _, err := storage.Stage(im.Library, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	defer im.Library.Remove(tmp)
	// The importer owns only this one replaceable file in the library.
	return im.Library.Rename(tmp, checkpoint)
}
