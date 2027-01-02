# Indexing performance

## Standalone HTML library

Three single-iteration samples per scenario on Linux amd64, Intel Core Ultra 7 155H, Go 1.27.3 and four workers. Each sample used disposable copies of the 153 EPUB fixtures. The catalog used Spanish, an expandable folder directory, folder filters, alphabetical author pages, series and management directories, the expandable change report and relative links to original files with reader previews disabled. The OS page cache was enabled. After timing, the harness checks the manifest, source folder memberships, folder links, book counts, shelf records across all pages, author entries, original links, suggested download names, output file types and thumbnail dimensions and runs a full digest audit.

| Scenario | Median | Observed range | Verified outcome |
| --- | ---: | ---: | --- |
| First generation | 1071.08 ms | 1042.77–1122.23 ms | 145 distinct book pages, 7 duplicates and 1 rejected EPUB |
| Rerun with one added PDF | 102.92 ms | 101.18–107.21 ms | 153 inputs reused, 146 distinct books |
| Unchanged rerun | 14.10 ms | 13.98–14.14 ms | 153 inputs reused |

These samples measure catalog generation. They exclude browser search time, interactive theme changes, trash recovery and cleanup. The timer includes folder checks, manifest loading, file discovery, hashing new books, generating thumbnails, rendering and publication. It excludes preparing input files, process launch, desktop UI and the follow-up audit. Each PDF sample includes loading the cached PDFium renderer and generating a cover for a one-page colored vector PDF. The standalone sample also indexes one line of embedded PDF text and verifies it after timing. OCR is disabled. Both harnesses decode the JPEG and verify its dimensions and color after timing. The initial compilation on first use is excluded and can add several seconds. Run `go test -run '^TestOfflineCatalog$' -count=1 ./internal/catalog` to populate the renderer cache, then run `go test -run '^$' -bench '^BenchmarkCatalog$' -benchtime=1x -count=1 ./internal/catalog` three times in separate processes. Enabling comic reader pages can require substantially more storage and processing time.

## Optional server measurements

Five independent single-iteration samples per scenario on Linux amd64, Intel Core Ultra 7 155H, Go 1.27.3, four importer workers and Meilisearch v1.6 in a localhost Docker container without a master key. The frontend build used Node.js 24.22.1 and Bun 1.4.4. All runs used the checked-in EPUB fixtures copied to temporary local directories. The OS page cache was left enabled.

| Scenario | Median | Observed range | Verified outcome |
| --- | ---: | ---: | --- |
| First import into a prepared empty index | 675.67 ms | 673.18–689.86 ms | 153 inputs, 145 indexed documents, 7 exact duplicates and 1 invalid EPUB |
| Reconnect and load the checkpoint with one new PDF | 131.95 ms | 124.00–141.00 ms | 153 inputs skipped, 1 new document, 146 documents total |
| Scheduled scan with unchanged inputs | 2.50 ms | 1.42–3.88 ms | 153 inputs skipped, 145 documents total |

The first import times directory discovery, parsing, hashing, synchronized copies, covers, the confirmed Meilisearch batch and checkpoint publication. Fixture preparation, service startup and initial index creation are outside the timer. The restart scenario includes a new Meilisearch client, index and settings checks, loading the persisted checkpoint, scanning the inbox and rendering the new PDF cover with compiled renderer code already cached. Process launch and HTTP server initialization are outside that measurement. The unchanged scan uses the running importer's in-memory receipts.

Each sample uses its own index. The harness verifies scan outcomes and checks the live document count after timing. This small, local workload does not predict throughput for network filesystems, very large collections or collections dominated by large PDF or RAR files.

## Reproduce the server measurements

Run from the repository root with Docker and the Go toolchain available. Use a disposable loopback Meilisearch instance. The live benchmark writes metadata from the repository fixtures to temporary indexes.

```sh
docker run --detach --rm --name booksing-bench \
  --publish 127.0.0.1:17700:7700 \
  --env MEILI_NO_ANALYTICS=true \
  getmeili/meilisearch:v1.6
export BOOKSING_TEST_MEILI=http://127.0.0.1:17700
unset BOOKSING_TEST_KEY
curl --fail --retry-connrefused --retry 8 "$BOOKSING_TEST_MEILI/health"
go test -count=1 -run '^TestMeiliImport$' ./internal/server
for sample in 1 2 3 4 5; do
  go test -run '^$' -bench '^BenchmarkMeiliImport$' -benchtime=1x -count=1 ./internal/server
done
docker stop booksing-bench
unset BOOKSING_TEST_MEILI
```

For isolated CPU and filesystem checks, run the following separately. `BenchmarkImport` uses an in-memory writer. `BenchmarkParseFile` reads one covered EPUB. Neither measures Meilisearch.

```sh
go test -run '^$' -bench '^BenchmarkImport$' -benchtime=1x -benchmem ./internal/importer
go test -run '^$' -bench '^BenchmarkParseFile$' -benchmem ./epub
```

## Tuning

Start with the automatic worker count. On storage with limited write concurrency, try fewer workers. Each worker can hold an archive directory and an image in memory. Look at scan counts alongside elapsed time. A large number of skipped files indicates that filesystem metadata checks dominate the scan. Large new files require a full copy and digest. Preserve both the checkpoint and the search data to reuse completed work.
