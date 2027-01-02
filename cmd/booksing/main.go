package main

import (
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/jariassuarez/booksing/v12/internal/catalog"
	"github.com/jariassuarez/booksing/v12/internal/desktop"
	"github.com/jariassuarez/booksing/v12/internal/server"
	"github.com/jariassuarez/booksing/v12/internal/version"
)

func run(args []string, out io.Writer) error {
	if len(args) == 0 {
		return desktop.Launch()
	}
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-version") {
		fmt.Fprintln(out, "Booksing", version.Current)
		return nil
	}
	if len(args) == 1 && args[0] == "serve" {
		return server.Serve()
	}
	return catalog.RunCLI(args, out)
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		slog.Error("booksing stopped", "err", err)
		os.Exit(1)
	}
}
