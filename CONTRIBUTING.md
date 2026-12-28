# Contributing to Booksing

## Local checks

Run these commands from the repository root. The desktop generator embeds the HTML templates, the application icon, Tk and any prepared OCR bundle for the target. Builds require Go 1.25 or newer. The web build steps apply to optional server releases. Go tests use temporary directories and do not require a live search service by default.

```sh
gofmt -l *.go epub/*.go comic/*.go internal/*/*.go
go generate .
go mod tidy -diff
go vet ./...
(cd internal/ocrworker && go mod tidy -diff && CGO_ENABLED=0 go vet ./...)
go test -race ./...
(cd web && bun install --frozen-lockfile && bun run typecheck && bun run generate)
go build -o booksing .
```

On Linux x86-64, `go generate .` runs `bin/prepare-ocr.sh`. It needs curl, GNU tar, sha256sum and zip. It fetches pinned runtime and model files, verifies their SHA-256 digests, builds the worker in its own Go module with CGO disabled and creates `ocr/linux/bundle.zip`. Run `bin/prepare-ocr.sh windows` to prepare a Windows build. The generated ZIP files are ignored by Git. A plain Go build from a clean checkout supports all features except OCR. The worker and models are required for `TestBundledOCR`, which uses a generated bilingual scan. When changing models or recognition settings, update `ocrMode` and verify the actual recognized text.

Run `bin/build-desktop.sh` on Linux x86-64 with the above tools and squashfs-tools installed. It prepares both OCR bundles and creates `dist/Booksing-x86_64.AppImage`, `dist/Booksing.exe` and `dist/SHA256SUMS`. For offline packaging, populate both Go module caches, set `BOOKSING_OCR_CACHE` to a directory of previously verified inputs (default `dist/ocr-cache`) and set `APPIMAGE_RUNTIME` to the pinned Type 2 runtime. Check the upstream digest when updating the runtime. The script runs the AppImage in extraction mode and checks its version against `VERSION`. The Windows build uses `-H=windowsgui` to avoid opening a console. For a native build with the prepared Windows bundle, run `go build -ldflags="-s -w -H=windowsgui" -o Booksing.exe .` in PowerShell.

With a graphical display, run `BOOKSING_TEST_GUI=1 go test -count=1 -run '^TestDesktop$' .` or prefix the command with `xvfb-run -a env` on headless Linux. Before shipping, check both desktop builds with the folder dialogs and default browser on their target platforms.

### Offline browser checks

Generate a catalog with a book in `COMICS/Marvel`, a duplicate in `LITERATURE`, another book in `COMICS PLUS` and a book at the root. Open `index.html` from disk. Verify that selecting `COMICS` includes the nested book once and excludes `COMICS PLUS`. Combine author, format and metadata filters, try a sort order and open a detail page. Verify Back restores the selection and that the folder links select the correct paths. Check the folder and author selection on the PDF search page, including a folder with no indexed PDFs. Repeat on a narrow screen and verify that Reset filters restores the entire shelf.

Run `BOOKSING_TEST_RELEASE=1 go test -count=1 -run '^TestLiveRelease$' .` to verify both packages from the latest public GitHub release. The test installs into temporary files without executing the downloads. Retain the asset names and publish stable tags in `vMAJOR.MINOR.PATCH` format.

For a live integration test and confirmed timing measurements, follow [Performance](docs/performance.md). For the UI workflow see [Web development](web/README.md).

## Coding principles

| Principle | Apply it here |
| --- | --- |
| KISS | Keep scan ownership in one loop. Prefer direct control flow, ordinary Go values and one visible owner for each resource. |
| YAGNI | Add a queue, cache, migration or new service only for a demonstrated workload or requirement. Document its failure behavior. |
| DRY | Keep format detection and normalization in the book layer, image bounds in `internal/media`, and publication in `storage.go`. Route all uploads through the importer. |
| Single responsibility | A parser reads metadata. Storage owns writes. The collector decides batch outcomes. HTTP handlers validate requests and choose responses. |
| Open/closed | Add a format through the format dispatch and reader contract. Reuse shared storage, checkpoint and indexing behavior. |
| Liskov substitution | A successful `AddBooks` means the backend confirmed the batch. Test doubles must preserve that guarantee and support failures. |
| Interface segregation | Give the importer only `bookWriter`. Keep search and retrieval operations in the service boundary that needs them. |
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
