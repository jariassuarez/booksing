package server

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/importer"
	"github.com/kelseyhightower/envconfig"
)

type configuration struct {
	importer.Config
	BindAddress string `default:"127.0.0.1:7132"`
	MeiliSecret string `default:""`
	LogLevel    string `default:"info"`
	WebHookURL  string `default:""`
}

func Serve() error {
	var cfg configuration
	if err := envconfig.Process("booksing", &cfg); err != nil {
		return err
	}
	if err := prepare(&cfg); err != nil {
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
		app.importer = &importer.Scanner{
			Inbox: inbox, Library: library, Failed: failed, Config: cfg.Config, Zone: zone,
			Writer: db, Wake: make(chan struct{}, 1),
		}
		if err := app.importer.LoadState(db.index.CreatedAt); err != nil {
			return err
		}
		go app.importer.RefreshLoop()
	}

	slog.Info("listening", "address", cfg.BindAddress)
	server := http.Server{Addr: cfg.BindAddress, Handler: app.routes(), ReadHeaderTimeout: 10 * time.Second}
	return server.ListenAndServe()
}

func prepare(cfg *configuration) error {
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
	if err := cfg.PrepareScan(); err != nil {
		return err
	}
	return cfg.PrepareDirs()
}
