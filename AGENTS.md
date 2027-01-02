# Repository Guidelines

## Project Structure

The executable starts in `cmd/booksing/`. Keep Tk in `internal/desktop/`, CLI flags and offline generation in `internal/catalog/`, and HTTP and Meilisearch in `internal/server/`. Both modes use `internal/importer/` for book metadata and scans and `internal/storage/` for file publication. Put format readers in `epub/` and `comic/`, and shared image, PDF, and Office helpers in `internal/`. The embedded version lives in `internal/version/VERSION`.

Edit `templates/` for the offline catalog’s HTML, CSS, and JavaScript. The optional Nuxt client lives in `web/`. Keep generation logic independent of Tk and Vue.

## Build and Development

Use Go 1.25 or newer. Run these commands from the repository root.

- `go build -o booksing ./cmd/booksing` builds the executable. Run `./booksing` to open the desktop window.
- `go run ./cmd/booksing -input ./testdata/import -output "$(mktemp -d)"` generates an offline catalog in a temporary directory.
- `go mod tidy -diff` checks module files for drift. `go vet ./...` checks for common Go mistakes.
- `bin/runLive.sh` starts Meilisearch and both development servers with fixture data. Install Docker, curl, Bun, and Air first.

After client changes, run `bun install --frozen-lockfile`, `bun run typecheck`, and `bun run generate` in `web/` before rebuilding the Go binary.

## Coding Style

Format Go files with `gofmt` and use tabs for indentation. Use mixedCase for private names and PascalCase for exported names. Follow the two-space indentation in `web/app.vue`. Keep format detection in the book layer and importer writes in `internal/storage/storage.go`.

## Testing and Benchmarks

Run `go test -race ./...` with Go’s standard `testing` package. Default tests need no live search service. Place `TestXxx` functions in adjacent `*_test.go` files. Use small generated fixtures or copies of `testdata/`. Verify source files remain byte-for-byte intact after failures and retries.

Follow [the benchmark protocol](docs/performance.md). Fix and verify software or harness defects, then rerun every affected measurement. Publish only verified current results with limitations. Omit debugging history and before-and-after comparisons unless requested. Withhold unresolved results and report blockers privately.

## Commits and Pull Requests

Use short imperative subjects such as “Preserve source folders.” Release commits follow `Release Booksing X.Y.Z with …`.

Describe the behavior change, link relevant issues, and list checks run. Include screenshots for visible changes when useful. Follow the [review checklist](CONTRIBUTING.md#review-checklist) and update requirements, specifications, and decision records when contracts change.
