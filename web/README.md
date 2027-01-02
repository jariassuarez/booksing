# Booksing web client

The optional server runs with `booksing serve`. The standalone HTML generator uses `templates/library.html` and has no Nuxt dependency.

The Vue interface is a client-rendered Nuxt app. It browses and searches the shared library, accepts uploads, shows metadata, opens PDFs and displays comic pages.

## Development

From this directory, install the locked dependencies and run Nuxt.

```sh
bun install --frozen-lockfile
bun run dev
```

Start the Go API from the repository root with `BOOKSING_BINDADDRESS=127.0.0.1:7133 go run ./cmd/booksing serve` and a configured Meilisearch service. The Nuxt dev server proxies `/api` to that address. Open [the development UI](http://127.0.0.1:3000).

For an isolated development session with Docker, curl, Bun and Air installed, run `bin/runLive.sh` from the repository root. It copies the fixtures, starts a local search container and runs both development servers. Its temporary data directory remains available after exit.

## Release build

```sh
bun run typecheck
bun run generate
cd ..
go build -o booksing ./cmd/booksing
```

Nuxt writes the static site to `web/embedded/public`. The Go build embeds that directory. Regenerate the site after client changes. A Go build without the generated site exposes the API and returns HTTP 503 for the UI.

## Manual checks

Try a query containing an ampersand, use Next and Previous, and reload the resulting URL. Check a query with no results and a disconnected search service. Upload a small supported file and refresh after indexing. Open a PDF, navigate a comic using both arrow keys, and verify that a downloaded file matches the input.
