package importer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/jariassuarez/booksing/v12/internal/storage"
)

type Config struct {
	AcceptedLanguages []string `default:""`
	MeiliAddress      string   `default:"http://localhost:7700"`
	MeiliIndex        string   `default:"booksing"`
	BookDir           string   `default:"./books/"`
	FailDir           string   `default:"./failed"`
	ImportDir         string   `default:"./import"`
	MaxSize           int64    `default:"0"`
	Timezone          string   `default:"Europe/Amsterdam"`
	Workers           int      `default:"0"`
}

func (cfg *Config) PrepareScan() error {
	if cfg.MaxSize < 0 || cfg.Workers < 0 || cfg.Workers > 64 {
		return errors.New("max size must be nonnegative and workers must be between 0 and 64")
	}
	if cfg.Workers == 0 {
		cfg.Workers = min(8, runtime.GOMAXPROCS(0))
	}
	for i, lang := range cfg.AcceptedLanguages {
		cfg.AcceptedLanguages[i] = FixLang(lang)
	}
	return nil
}

func (cfg *Config) PrepareDirs() error {
	dirs := []*string{&cfg.BookDir}
	if cfg.ImportDir != "" {
		dirs = append(dirs, &cfg.ImportDir, &cfg.FailDir)
	}
	for i, dir := range dirs {
		if *dir == "" {
			return errors.New("empty destination directory")
		}
		abs, err := filepath.Abs(*dir)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(abs, 0755); err != nil {
			return err
		}
		*dir, err = filepath.EvalSymlinks(abs)
		if err != nil {
			return err
		}
		for _, other := range dirs[:i] {
			if storage.Within(*dir, *other) || storage.Within(*other, *dir) {
				return fmt.Errorf("directories must be separate: %q and %q", *dir, *other)
			}
		}
	}
	return nil
}
