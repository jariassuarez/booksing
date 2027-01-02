package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

func TestFolderHistory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("AppData", dir)
	h := loadFolders()
	if len(h.Inputs)+len(h.Outputs) != 0 {
		t.Fatal(h)
	}
	output := filepath.Join(dir, "Mi colección [2026] {a} & b")
	h.Outputs = recentFolders(output, h.Outputs)
	for i := 0; i < 12; i++ {
		h.Inputs = recentFolders(filepath.Join(dir, fmt.Sprint(i)), h.Inputs)
	}
	h.Inputs = recentFolders(filepath.Join(dir, "7"), h.Inputs)
	testutil.Check(t, h.save())
	got := loadFolders()
	if !slices.Equal(got.Inputs, h.Inputs) || len(got.Inputs) != 10 || got.Inputs[0] != filepath.Join(dir, "7") ||
		got.Inputs[1] != filepath.Join(dir, "11") || got.Inputs[9] != filepath.Join(dir, "2") ||
		!slices.Equal(got.Outputs, []string{output}) {
		t.Fatal(got)
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) || updatesEnabled() {
		t.Fatal("folder history changed output or update preferences")
	}
	path, err := desktopPreference("folders.json")
	testutil.Check(t, err)
	testutil.Check(t, os.WriteFile(path, []byte("{"), 0600))
	if h := loadFolders(); len(h.Inputs)+len(h.Outputs) != 0 {
		t.Fatal(h)
	}
}
