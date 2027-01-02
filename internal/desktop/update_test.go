package desktop

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

type releaseTransport func(*http.Request) (*http.Response, error)

func (f releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func mockUpdate(t *testing.T, asset, data string, downloads *atomic.Int32) updater {
	t.Helper()
	target := filepath.Join(t.TempDir(), "My app")
	testutil.Check(t, os.WriteFile(target, []byte("current"), 0755))
	client := &http.Client{Transport: releaseTransport(func(req *http.Request) (*http.Response, error) {
		var body string
		switch req.URL.String() {
		case latestReleaseURL:
			body = fmt.Sprintf(`{"tag_name":"v99.10.0","assets":[{"name":%q,"state":"uploaded","size":%d,"digest":"sha256:%x"}]}`, asset, len(data), sha256.Sum256([]byte(data)))
		case releasesURL + "/download/v99.10.0/" + asset:
			downloads.Add(1)
			body = data
		default:
			return nil, fmt.Errorf("unexpected URL %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	return updater{client: client, target: target, asset: asset}
}

func TestReleaseSelection(t *testing.T) {
	var downloads atomic.Int32
	u := mockUpdate(t, windowsAsset, "next", &downloads)
	for _, current := range []string{"99.10.0", "99.11.0", "100.0.0"} {
		got, err := u.latest(t.Context(), current)
		if got != nil || err != nil {
			t.Fatal("offered an old update", current, got, err)
		}
	}
	got, err := u.latest(t.Context(), "99.9.9")
	testutil.Check(t, err)
	if got == nil || got.asset.Name != windowsAsset || downloads.Load() != 0 {
		t.Fatal("expected metadata only for a newer update")
	}
	for _, tc := range []struct {
		json string
		fail bool
	}{
		{`{"tag_name":"v99.0.0","draft":true}`, false},
		{`{"tag_name":"v99.0.0","prerelease":true}`, false},
		{`{"tag_name":"v99.0.0-rc.2"}`, false},
		{`{"tag_name":"v99.0.0/other"}`, true},
		{`{"tag_name":"v99.0.0","assets":[{"name":"Booksing.exe","state":"uploaded","size":1}]}`, true},
		{`{"tag_name":"v99.0.0","assets":[{"name":"Booksing-x86_64.AppImage"}]}`, true},
		{`invalid`, true},
		{strings.Repeat(" ", 1<<20) + `{}`, true},
	} {
		u.client.Transport = releaseTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(tc.json))}, nil
		})
		got, err = u.latest(t.Context(), "12.3.0")
		if got != nil || (err != nil) != tc.fail {
			t.Fatalf("unexpected result %v, %v", got, err)
		}
	}
}

func TestUpdateDownload(t *testing.T) {
	for _, name := range []string{windowsAsset, linuxAsset} {
		t.Run(name, func(t *testing.T) {
			var downloads atomic.Int32
			u := mockUpdate(t, name, "new release", &downloads)
			found, err := u.latest(t.Context(), "12.3.0")
			testutil.Check(t, err)
			for _, change := range []func(*releaseAsset){
				func(a *releaseAsset) { a.Digest = "sha256:" + strings.Repeat("0", 64) },
				func(a *releaseAsset) { a.Size-- },
				func(a *releaseAsset) { a.Size++ },
			} {
				bad := *found
				change(&bad.asset)
				if u.install(&bad) == nil || string(testutil.ReadFile(t, u.target)) != "current" {
					t.Fatal("invalid download affected current install")
				}
			}
			testutil.Check(t, u.install(found))
			if string(testutil.ReadFile(t, u.target)) != "new release" {
				t.Fatal("missing updated program")
			}
			info, err := os.Stat(u.target)
			testutil.Check(t, err)
			if name == linuxAsset && info.Mode().Perm()&0100 == 0 && filepath.Separator == '/' {
				t.Fatal("lost executable permission")
			}
			entries, err := os.ReadDir(filepath.Dir(u.target))
			testutil.Check(t, err)
			want := 1
			if name == windowsAsset {
				want++
				if string(testutil.ReadFile(t, u.target+".previous")) != "current" {
					t.Fatal("missing original executable for rollback")
				}
			}
			if len(entries) != want {
				t.Fatal("leftover downloads", entries)
			}
		})
	}
}

func TestRestartCommand(t *testing.T) {
	dir := t.TempDir()
	for _, mode := range []struct {
		asset, mount string
		extracted    bool
	}{
		{windowsAsset, "", false},
		{linuxAsset, ".mount_Book", false},
		{linuxAsset, "appimage_extracted_ABCD", true},
	} {
		t.Setenv("APPDIR", filepath.Join(dir, mode.mount))
		u := updater{asset: mode.asset, target: filepath.Join(dir, "My Library", mode.asset)}
		cmd := restartCommand(u)
		if cmd.Path != u.target || cmd.Args[0] != u.target {
			t.Fatal("restart should target the installed package", cmd.Path)
		}
		if mode.extracted {
			if len(cmd.Args) != 2 || cmd.Args[1] != "--appimage-extract-and-run" {
				t.Fatal(cmd.Args)
			}
		} else if len(cmd.Args) != 1 {
			t.Fatal(cmd.Args)
		}
	}
}

func TestBooksingCommand(t *testing.T) {
	const module = "github.com/jariassuarez/booksing/v12"
	for path, want := range map[string]bool{
		module:                     true,
		module + "/cmd/booksing":   true,
		module + "/cmd/other":      false,
		"example.com/cmd/booksing": false,
		"":                         false,
	} {
		if booksingCommand(path) != want {
			t.Errorf("unexpected backup recognition for %q", path)
		}
	}
}

func TestWindowsUpdateRollback(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	testutil.Check(t, err)
	defer root.Close()
	testutil.Check(t, root.WriteFile("Booksing.exe", []byte("current"), 0600))
	if replaceWindowsApp(root, "Booksing.exe", "missing") == nil || string(testutil.ReadFile(t, filepath.Join(dir, "Booksing.exe"))) != "current" {
		t.Fatal("failed replacement did not restore executable")
	}
	testutil.Check(t, root.WriteFile("Booksing.exe.previous", []byte("mine"), 0600))
	if replaceWindowsApp(root, "Booksing.exe", "missing") == nil || string(testutil.ReadFile(t, filepath.Join(dir, "Booksing.exe.previous"))) != "mine" {
		t.Fatal("backup conflict overwritten")
	}
}

func TestUpdateRedirects(t *testing.T) {
	original, err := http.NewRequest(http.MethodGet, releasesURL+"/download/v12.3.0/Booksing.exe", nil)
	testutil.Check(t, err)
	for _, address := range []string{"https://release-assets.githubusercontent.com/download", "http://github.com/download", "https://example.org/download"} {
		req, err := http.NewRequest(http.MethodGet, address, nil)
		testutil.Check(t, err)
		if (updateRedirect(req, []*http.Request{original}) == nil) != strings.HasPrefix(address, "https://release-assets.") {
			t.Error(address)
		}
	}
}

// Exercise GitHub and both real package downloads only on explicit request.
// The target is always a disposable file. Downloaded code is never executed.
func TestLiveRelease(t *testing.T) {
	if os.Getenv("BOOKSING_TEST_RELEASE") != "1" {
		t.Skip("set BOOKSING_TEST_RELEASE=1 for the public release check")
	}
	for _, name := range []string{windowsAsset, linuxAsset} {
		u := desktopUpdater()
		u.asset, u.target = name, filepath.Join(t.TempDir(), name)
		testutil.Check(t, os.WriteFile(u.target, []byte("current"), 0755))
		update, err := u.latest(context.Background(), "12.0.0")
		testutil.Check(t, err)
		if update == nil {
			t.Fatal("no newer release")
		}
		testutil.Check(t, u.install(update))
		t.Log(update.tag, name, update.asset.Digest)
	}
}
