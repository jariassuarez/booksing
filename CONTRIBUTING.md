# Contributing to Booksing

## Local checks

Run these commands from the repository root. The desktop generator embeds the HTML templates, the application icon and Tk. Builds require Go 1.25 or newer. The web build steps apply to optional server releases. Go tests use temporary directories and do not require a live search service by default.

```sh
gofmt -l cmd comic epub internal templates/*.go web/*.go
go mod tidy -diff
go vet ./...
go test -race ./...
(cd web && bun install --frozen-lockfile && bun run typecheck && bun run generate)
go build -o booksing ./cmd/booksing
```

Run `bin/build-desktop.sh` on Linux x86-64 with curl, gzip, zip and squashfs-tools installed. It creates `dist/Booksing-x86_64.AppImage`, `dist/Booksing.exe`, `dist/Booksing-windows-amd64.zip` and `dist/SHA256SUMS`. To supply the pinned AppImage Type 2 runtime offline, set `APPIMAGE_RUNTIME` to its local path. Check the upstream digest when updating the runtime. The script runs the AppImage in extraction mode and checks its version against `internal/version/VERSION`. The Windows build uses `-H=windowsgui` to avoid opening a console. For the Windows release, a temporary Go overlay embeds the compressed PDFium module from the pinned dependency. Verify that extracting the ZIP gives exactly the standalone executable. For a native Windows build in PowerShell, run `go build -ldflags="-s -w -H=windowsgui" -o Booksing.exe ./cmd/booksing`.

With local Tesseract and both Spanish and English language data installed, run `BOOKSING_TEST_OCR=1 go test -count=1 -run '^TestTesseractOCR$' ./internal/catalog` to verify bilingual scan recognition and index reuse.

With a graphical display, run `BOOKSING_TEST_GUI=1 go test -count=1 -run '^TestDesktop$' ./internal/desktop` or prefix the command with `xvfb-run -a env` on headless Linux. Before shipping, check both desktop builds with the folder dialogs and default browser on their target platforms.

### Offline browser checks

Run `BOOKSING_TEST_BROWSER=chromium go test -count=1 -run '^TestCatalogBrowser$' ./internal/catalog` with Chromium installed. The test opens disposable file URLs in a temporary profile and checks editing, themes, document filtering, background search and the fallback without workers.

Generate a catalog with a book in `COMICS/Marvel`, a duplicate in `LITERATURE`, another book in `COMICS PLUS` and a book at the root. Open `index.html` from disk. In **Folders**, expand `COMICS` and `Marvel`, open the book and go Back. Check that the open branches return and that a search reveals matching books and their ancestors. Use the grid icon to open the corresponding shelf. In **Options**, check that expanding a branch preserves the current filter and selecting `COMICS` includes the nested book once and excludes `COMICS PLUS`. Combine author, format and metadata filters, try a sort order and open a detail page. Verify Back restores the selection and that the folder links select the correct paths. Check the folder and author selection on the content search page, including a folder with no indexed documents. Repeat on a narrow screen and verify that Reset filters restores the entire shelf.

Include `Café`, `café`, `Cafe` and `Cafés` in metadata, Word paragraphs, Excel cells and PDF pages. Test **Match case and accents** and **Whole words** independently and together. Check that the shelf passes those settings and the query to content search. Open hits on later pages of the Office reader, switch worksheets, and verify PDF page numbers.

Include more than 36 books and check searches and sorts that move later entries onto page one. Filter Word and Excel files by folder and format and open their original links. On a loopback HTTP server, delay JPEG responses while serving HTML, CSS and JavaScript normally. Verify that at most two shelf thumbnails are waiting and that you can still navigate between Folders, Authors and All books.

Run `BOOKSING_TEST_RELEASE=1 go test -count=1 -run '^TestLiveRelease$' ./internal/desktop` to verify both packages from the latest public GitHub release. The test installs into temporary files without executing the downloads. Retain the asset names and publish stable tags in `vMAJOR.MINOR.PATCH` format.

For a live integration test and confirmed timing measurements, follow [Performance](docs/performance.md). For the UI workflow see [Web development](web/README.md).

## Coding principles

| Principle | Apply it here |
| --- | --- |
| KISS | Keep scan ownership in one loop. Prefer direct control flow, ordinary Go values and one visible owner for each resource. |
| YAGNI | Add a queue, cache, migration or new service only for a demonstrated workload or requirement. Document its failure behavior. |
| DRY | Keep format detection and normalization in the book layer, image bounds in `internal/media`, and publication in `internal/storage/storage.go`. Route all uploads through the importer. |
| Single responsibility | A parser reads metadata. Storage owns writes. The collector decides batch outcomes. HTTP handlers validate requests and choose responses. |
| Open/closed | Add a format through the format dispatch and reader contract. Reuse shared storage, checkpoint and indexing behavior. |
| Liskov substitution | A successful `AddBooks` means the backend confirmed the batch. Test doubles must preserve that guarantee and support failures. |
| Interface segregation | Give the importer only `importer.Writer`. Keep search and retrieval operations in the service boundary that needs them. |
| Dependency inversion | Pass the writer into the importer. Confine SDK types to the search adapter and its startup wiring. |
| Separation of concerns | Tk owns desktop widgets and Vue owns web controls. Keep the generator independent of both. Go owns import policy, search parameters, document lookup and file access. Keep deployment-specific values in configuration. |

## Review checklist

- Keep existing inbox files intact on success, malformed input, exclusion, duplicate content, interruption and downstream failure. Test conflicts using sentinel files and byte comparisons.
- Check every write, close resources promptly, bound new goroutines and read sizes, and test the last partial batch. Add retry and restart coverage when changing state transitions.
- Keep the persisted checkpoint compatible or version it deliberately. Document rebuild and rollback steps for storage or identity changes.
- Use small, generated fixtures for new formats. Exercise supported files, unreadable metadata and missing optional fields. Verify downloads byte for byte.
- Run the race detector when changing workers, channels or shared state. Confirm failure responses as well as successful requests.
- Verify every measured outcome. Fix software or harness defects and rerun affected measurements before publishing. Report the workload, environment, exclusions and limitations.
- Update the [requirements](docs/requirements.md), [specification](docs/specification.md) and [decision records](docs/adr/README.md) when a contract or trade-off changes.
