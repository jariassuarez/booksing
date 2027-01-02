package testutil

import (
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

// Always import disposable copies. Restrict the input to the two fixture sets
// and fail the run if the workload or the expected output changes.
func CopyCorpus(t testing.TB, inbox *os.Root) {
	t.Helper()

	total := 0
	for _, dir := range []string{"gutenberg", "odd-collection"} {
		Check(t, inbox.Mkdir(dir, 0755))
		files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "import", dir, "*.epub"))
		Check(t, err)
		for _, path := range files {
			Check(t, inbox.WriteFile(filepath.Join(dir, filepath.Base(path)), ReadFile(t, path), 0444))
			total++
		}
	}
	if total != 153 {
		t.Fatalf("expected 153 fixture inputs, found %d", total)
	}
}

func QuietBenchmark(b *testing.B) {
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.DiscardHandler))
	b.Cleanup(func() { slog.SetDefault(previous) })
}
