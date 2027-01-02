package desktop

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/storage"
	"github.com/jariassuarez/booksing/v12/internal/version"
	"golang.org/x/mod/semver"
)

const (
	latestReleaseURL = "https://api.github.com/repos/jariassuarez/booksing/releases/latest"
	releasesURL      = "https://github.com/jariassuarez/booksing/releases"
	windowsAsset     = "Booksing.exe"
	linuxAsset       = "Booksing-x86_64.AppImage"
)

type releaseAsset struct {
	Name, State, Digest string
	Size                int64
}

type availableUpdate struct {
	tag   string
	asset releaseAsset
}

type updater struct {
	client *http.Client
	asset  string
	target string
}

func desktopUpdater() updater {
	u := updater{client: &http.Client{Timeout: 5 * time.Minute, CheckRedirect: updateRedirect}}
	if runtime.GOARCH != "amd64" {
		return u
	}
	exe, err := os.Executable()
	if err != nil {
		return u
	}
	switch runtime.GOOS {
	case "windows":
		u.asset, u.target = windowsAsset, exe
	case "linux":
		// The executable inside an AppImage runs from a temporary mount or
		// extraction directory. Only replace the outer, original AppImage.
		dir, path := os.Getenv("APPDIR"), os.Getenv("APPIMAGE")
		if filepath.IsAbs(dir) && filepath.IsAbs(path) && exe == filepath.Join(dir, "usr/bin/booksing") {
			u.asset, u.target = linuxAsset, path
		}
	}
	return u
}

func updateRedirect(req *http.Request, via []*http.Request) error {
	if len(via) < 5 && req.URL.Scheme == "https" && req.URL.User == nil && via[0].URL.Host == "github.com" {
		switch req.URL.Host {
		case "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
			return nil
		}
	}
	return errors.New("unexpected release redirect")
}

func (u updater) get(ctx context.Context, address string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Booksing/"+version.Current)
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

func (u updater) latest(ctx context.Context, current string) (*availableUpdate, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	body, err := u.get(ctx, latestReleaseURL)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(body, limit+1))
	if err != nil || len(data) > limit {
		return nil, errors.New("cannot read release metadata")
	}
	var release struct {
		Tag               string `json:"tag_name"`
		Draft, Prerelease bool
		Assets            []releaseAsset
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return nil, err
	}
	tag := release.Tag
	if release.Draft || release.Prerelease || semver.Prerelease(tag) != "" {
		return nil, nil
	}
	if !semver.IsValid("v"+current) || tag == "" || semver.Canonical(tag) != tag {
		return nil, errors.New("invalid release version")
	}
	if semver.Compare(tag, "v"+current) <= 0 {
		return nil, nil
	}
	if u.asset == "" {
		return &availableUpdate{tag: tag}, nil
	}
	for _, asset := range release.Assets {
		if asset.Name != u.asset || asset.State != "uploaded" {
			continue
		}
		raw, ok := strings.CutPrefix(asset.Digest, "sha256:")
		sum, err := hex.DecodeString(raw)
		if ok && err == nil && len(sum) == sha256.Size && asset.Size > 0 && asset.Size <= 200<<20 {
			return &availableUpdate{tag: tag, asset: asset}, nil
		}
	}
	return nil, errors.New("no verifiable release asset")
}

func (u updater) install(update *availableUpdate) error {
	if u.target == "" || u.asset == "" || u.asset != update.asset.Name {
		return errors.New("no matching installation")
	}
	root, err := os.OpenRoot(filepath.Dir(u.target))
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(u.target)
	before, err := root.Lstat(name)
	if err != nil || !before.Mode().IsRegular() {
		return errors.New("cannot update this installation")
	}
	// The repository, tag format and platform filename are fixed locally.
	// Never follow a download URL supplied in release metadata.
	body, err := u.get(context.Background(), releasesURL+"/download/"+update.tag+"/"+u.asset)
	if err != nil {
		return err
	}
	defer body.Close()
	size := update.asset.Size
	tmp, digest, err := storage.Stage(root, io.LimitReader(body, size+1), size)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	if !strings.EqualFold("sha256:"+digest, update.asset.Digest) {
		return errors.New("download checksum mismatch")
	}
	if err := root.Chmod(tmp, before.Mode().Perm()); err != nil {
		return err
	}
	now, err := root.Lstat(name)
	if err != nil || !os.SameFile(before, now) || storage.Stamp(before) != storage.Stamp(now) {
		return errors.New("installation changed during download")
	}
	if u.asset == windowsAsset {
		return replaceWindowsApp(root, name, tmp)
	}
	return root.Rename(tmp, name)
}

// Older backups were built from the module root.
func booksingCommand(path string) bool {
	const module = "github.com/jariassuarez/booksing/v12"
	return path == module || path == module+"/cmd/booksing"
}

// Keep the previous Windows executable for manual rollback until the next update.
func replaceWindowsApp(root *os.Root, name, tmp string) error {
	previous := name + ".previous"
	if info, err := root.Lstat(previous); err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("cannot replace %s", previous)
		}
		build, err := buildinfo.ReadFile(filepath.Join(root.Name(), previous))
		if err != nil || !booksingCommand(build.Path) {
			return fmt.Errorf("unrecognized backup %s", previous)
		}
		if err := root.Remove(previous); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := root.Rename(name, previous); err != nil {
		return err
	}
	if err := root.Rename(tmp, name); err != nil {
		if rollback := root.Rename(previous, name); rollback != nil {
			return fmt.Errorf("restore %s from %s: %w", name, previous, rollback)
		}
		return err
	}
	return nil
}
