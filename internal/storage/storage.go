package storage

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Stage writes a private file in the destination filesystem. Only the caller
// that created it may remove it. Scans ignore unfinished files.
func Stage(root *os.Root, src io.Reader, size int64) (name, digest string, err error) {
	name = ".booksing-" + rand.Text() + ".tmp"
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", "", err
	}
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), src)
	if err == nil && n != size {
		err = io.ErrUnexpectedEOF
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		root.Remove(name)
		return "", "", err
	}
	return name, fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// Linking a completed temporary file is atomic and never replaces an existing
// path. Retries may reuse an existing regular file only after checking its bytes.
func Publish(root *os.Root, tmp, target, digest string) error {
	if err := root.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	err := root.Link(tmp, target)
	if !errors.Is(err, fs.ErrExist) {
		return err
	}
	info, err := root.Lstat(target)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("destination is not a regular file: %s", target)
	}
	f, err := root.Open(target)
	if err != nil {
		return err
	}
	defer f.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, f); err != nil {
		return err
	}
	if fmt.Sprintf("%x", hash.Sum(nil)) != digest {
		return fmt.Errorf("different content at %s", target)
	}
	return nil
}

func Store(root *os.Root, target string, src io.Reader, size int64) error {
	tmp, digest, err := Stage(root, src, size)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	return Publish(root, tmp, target, digest)
}
