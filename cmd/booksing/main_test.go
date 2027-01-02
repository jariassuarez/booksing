package main

import (
	"strings"
	"testing"

	"github.com/jariassuarez/booksing/v12/internal/version"
)

func TestCommand(t *testing.T) {
	for _, flag := range []string{"-version", "--version"} {
		var out strings.Builder
		if err := run([]string{flag}, &out); err != nil || out.String() != "Booksing "+version.Current+"\n" {
			t.Fatalf("%s returned %q, %v", flag, out.String(), err)
		}
	}
	var out strings.Builder
	if err := run([]string{"-help"}, &out); err != nil || !strings.Contains(out.String(), "-input") {
		t.Fatalf("catalog help returned %q, %v", out.String(), err)
	}

	// Fail during configuration, before opening folders or contacting Meilisearch.
	t.Setenv("BOOKSING_WORKERS", "invalid")
	if err := run([]string{"serve"}, &out); err == nil || !strings.Contains(err.Error(), "BOOKSING_WORKERS") {
		t.Fatalf("expected the server configuration error, got %v", err)
	}
}
