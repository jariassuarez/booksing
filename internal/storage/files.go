package storage

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const RecoveryDir = ".booksing-trash"

type FileStamp struct {
	Size     int64
	Modified int64
}

func Stamp(info fs.FileInfo) FileStamp {
	return FileStamp{Size: info.Size(), Modified: info.ModTime().UnixNano()}
}

func Regular(root *os.Root, path string, size int64) bool {
	info, err := root.Lstat(path)
	return err == nil && info.Mode().IsRegular() && (size < 0 || info.Size() == size)
}

func Within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

type ScanReader struct {
	Context context.Context
	io.Reader
}

func (r ScanReader) Read(p []byte) (int, error) {
	if r.Context != nil && r.Context.Err() != nil {
		return 0, r.Context.Err()
	}
	return r.Reader.Read(p)
}
