package catalog

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/jariassuarez/booksing/v12/internal/storage"
)

// Only files stored by the generator can be retired. Never infer ownership
// from a directory scan. Explicitly exclude preserved files and user edits.
var generatedPath = regexp.MustCompile(`^((pages|authors)/[a-f0-9]{64}\.html|covers/[a-f0-9]{64}(-p|-custom-[a-f0-9]{64})?\.jpg|(epub|office)-text/[a-f0-9]{64}\.js|pdf-text/[a-f0-9]{64}-(text|ocr-[a-z+]+)\.js|images/[a-f0-9]{64}/[0-9]{5,}\.(jpg|png|gif|webp))$`)

func (next *catalogState) trackObsolete(old catalogState) {
	candidates := maps.Clone(old.Obsolete)
	if candidates == nil {
		candidates = make(map[string]string)
	}
	old.artifacts(func(a artifact, _ string) {
		if a.Digest != "" {
			candidates[a.Path] = a.Digest
		}
	})
	if old.PageSignature == "" {
		for hash, b := range old.Retired {
			candidates["pages/"+hash+".html"] = b.Digest
		}
		for path, a := range old.AuthorPages {
			if a.Signature == "" {
				candidates[path] = a.Digest
			}
		}
	}
	next.artifacts(func(a artifact, _ string) { delete(candidates, a.Path) })
	maps.DeleteFunc(candidates, func(path, digest string) bool { return digest == "" || !generatedPath.MatchString(path) })
	if len(candidates) == 0 {
		candidates = nil
	}
	next.Obsolete = candidates
}

type MaintenanceFile struct {
	Path, Original string
	digest         string
	Info           fs.FileInfo
}

type MaintenancePlan struct {
	Dir      string
	Cleanup  bool
	manifest string
	Files    []MaintenanceFile
}

var trashSlot = regexp.MustCompile(`^[A-Z2-7]{26,}$`)

func trashOriginal(path string) string {
	if !filepath.IsLocal(path) || filepath.Clean(path) != path {
		return ""
	}
	name := filepath.Base(path)
	slot := filepath.Dir(path)
	trash := filepath.Dir(slot)
	if filepath.Base(trash) != storage.RecoveryDir || !trashSlot.MatchString(filepath.Base(slot)) || importer.ContentType(importer.FormatOf(name)) == "" {
		return ""
	}
	parent := filepath.Dir(trash)
	for _, part := range strings.Split(filepath.ToSlash(parent), "/") {
		if strings.EqualFold(part, storage.RecoveryDir) {
			return ""
		}
	}
	return filepath.Join(parent, name)
}

// Read exactly the manifest used for the preview. Neither the input tree
// nor a relocation operation is needed to clean generated output.
func (c *catalog) cleanupManifest() (string, error) {
	data, err := c.root.ReadFile(catalogManifest)
	if err != nil {
		return "", err
	}
	if err = c.decodeManifest(data); err != nil {
		return "", err
	}
	if c.old.Version != catalogVersion || c.old.Index.Path == "" {
		return "", errors.New("generate the catalog first")
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), nil
}

func (p *MaintenancePlan) Preview(ctx context.Context) error {
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	p.Files = nil
	if !p.Cleanup {
		return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if !d.Type().IsRegular() {
				return nil
			}
			path = filepath.FromSlash(path)
			original := trashOriginal(path)
			if original == "" {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			if info.Mode().IsRegular() {
				p.Files = append(p.Files, MaintenanceFile{Path: path, Original: original, Info: info})
			}
			return nil
		})
	}
	c := catalog{root: root}
	p.manifest, err = c.cleanupManifest()
	if err != nil {
		return err
	}
	candidates := maps.Clone(c.old.Obsolete)
	c.old.artifacts(func(a artifact, _ string) { delete(candidates, a.Path) })
	for _, path := range slices.Sorted(maps.Keys(candidates)) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !generatedPath.MatchString(path) {
			continue
		}
		info, err := plainFile(root, path)
		if err != nil {
			continue
		}
		digest, err := digestContext(ctx, root, path)
		if err == nil && digest == candidates[path] {
			p.Files = append(p.Files, MaintenanceFile{Path: path, digest: digest, Info: info})
		}
	}
	return ctx.Err()
}

// Refuse aliases, including a symlink introduced since the preview.
func plainFile(root *os.Root, path string) (fs.FileInfo, error) {
	for dir := filepath.Dir(path); dir != "."; dir = filepath.Dir(dir) {
		info, err := root.Lstat(dir)
		if err != nil || !info.IsDir() {
			return nil, fmt.Errorf("invalid directory %q", dir)
		}
	}
	info, err := root.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("invalid file %q", path)
	}
	return info, nil
}

func (f MaintenanceFile) unchanged(root *os.Root) error {
	info, err := plainFile(root, f.Path)
	if err != nil || !os.SameFile(info, f.Info) || storage.Stamp(info) != storage.Stamp(f.Info) {
		return fmt.Errorf("file changed since preview: %q", f.Path)
	}
	return nil
}

func (p MaintenancePlan) Restore(index int) error {
	if p.Cleanup || index < 0 || index >= len(p.Files) {
		return errors.New("select a trash entry")
	}
	f := p.Files[index]
	if f.Original == "" || trashOriginal(f.Path) != f.Original {
		return errors.New("invalid trash entry")
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	if err = f.unchanged(root); err != nil {
		return err
	}
	// The recovery slot is on the original filesystem. Link exclusively so
	// a competing restore or a new file can never be overwritten.
	if err = root.Link(f.Path, f.Original); err != nil {
		return err
	}
	if err = f.unchanged(root); err != nil {
		return err
	}
	if err = root.Remove(f.Path); err != nil {
		return err
	}
	root.Remove(filepath.Dir(f.Path)) // Only remove an empty slot.
	return nil
}

func (p MaintenancePlan) Clean() error {
	if !p.Cleanup || p.manifest == "" {
		return errors.New("preview cleanup first")
	}
	root, err := os.OpenRoot(p.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	c := catalog{root: root}
	if digest, err := c.cleanupManifest(); err != nil || digest != p.manifest {
		return errors.New("catalog changed since preview")
	}
	for _, f := range p.Files {
		if !generatedPath.MatchString(f.Path) || c.old.Obsolete[f.Path] != f.digest {
			return errors.New("invalid cleanup selection")
		}
		if err = f.unchanged(root); err != nil {
			return err
		}
		if digest, err := fileDigest(root, f.Path); err != nil || digest != f.digest {
			return fmt.Errorf("changed file %q", f.Path)
		}
	}
	if digest, err := fileDigest(root, catalogManifest); err != nil || digest != p.manifest {
		return errors.New("catalog changed since preview")
	}
	for _, f := range p.Files {
		if err = f.unchanged(root); err != nil {
			return err
		}
		if err = root.Remove(f.Path); err != nil {
			return err
		}
		delete(c.old.Obsolete, f.Path)
	}
	return c.save(c.old)
}
