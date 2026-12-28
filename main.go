package main

import (
	_ "embed"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kelseyhightower/envconfig"
)

//go:embed VERSION
var versionFile string

var version = strings.TrimSpace(versionFile)

type configuration struct {
	AcceptedLanguages []string `default:""`
	BindAddress       string   `default:"127.0.0.1:7132"`
	MeiliAddress      string   `default:"http://localhost:7700"`
	MeiliIndex        string   `default:"booksing"`
	MeiliSecret       string   `default:""`
	BookDir           string   `default:"./books/"`
	FailDir           string   `default:"./failed"`
	ImportDir         string   `default:"./import"`
	LogLevel          string   `default:"info"`
	MaxSize           int64    `default:"0"`
	Timezone          string   `default:"Europe/Amsterdam"`
	WebHookURL        string   `default:""`
	Workers           int      `default:"0"`
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		slog.Error("booksing stopped", "err", err)
		os.Exit(1)
	}
}

func serve() error {
	var cfg configuration
	if err := envconfig.Process("booksing", &cfg); err != nil {
		return err
	}
	if err := cfg.prepare(); err != nil {
		return err
	}
	zone, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return err
	}
	db, err := NewMeiliSearch(cfg.MeiliAddress, cfg.MeiliSecret, cfg.MeiliIndex)
	if err != nil {
		return err
	}
	library, err := os.OpenRoot(cfg.BookDir)
	if err != nil {
		return err
	}
	defer library.Close()
	app := booksingApp{searchDB: db, library: library, cfg: cfg}
	if cfg.ImportDir != "" {
		inbox, err := os.OpenRoot(cfg.ImportDir)
		if err != nil {
			return err
		}
		defer inbox.Close()
		failed, err := os.OpenRoot(cfg.FailDir)
		if err != nil {
			return err
		}
		defer failed.Close()
		app.importer = &importer{
			inbox: inbox, library: library, failed: failed, cfg: cfg, zone: zone,
			writer: db, wake: make(chan struct{}, 1),
		}
		if err := app.importer.loadState(db.index.CreatedAt); err != nil {
			return err
		}
		go app.importer.refreshLoop()
	}

	slog.Info("listening", "address", cfg.BindAddress)
	server := http.Server{Addr: cfg.BindAddress, Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second}
	return server.ListenAndServe()
}

func (cfg *configuration) prepare() error {
	if port := os.Getenv("PORT"); port != "" {
		cfg.BindAddress = ":" + port
	}
	if strings.EqualFold(cfg.LogLevel, "warning") {
		cfg.LogLevel = "warn"
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		return err
	}
	slog.SetLogLoggerLevel(level)
	if cfg.WebHookURL != "" {
		u, err := url.Parse(cfg.WebHookURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return errors.New("invalid BOOKSING_WEBHOOKURL")
		}
	}
	if err := cfg.prepareScan(); err != nil {
		return err
	}
	return cfg.prepareDirs()
}

func (cfg *configuration) prepareScan() error {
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

func (cfg *configuration) prepareDirs() error {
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
			if within(*dir, *other) || within(*other, *dir) {
				return fmt.Errorf("directories must be separate: %q and %q", *dir, *other)
			}
		}
	}
	return nil
}

func within(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}
