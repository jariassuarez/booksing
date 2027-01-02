# Optional web server

Use this mode for a shared web app with Meilisearch and uploads. The [standalone generator](../README.md) runs independently.

The uploader accepts EPUB, PDF, CBZ, CBR, DOCX, XLSX, XLSM and XLS. Word and Excel files are searchable by metadata and available as original downloads. Read PDFs and comics directly in the browser.

## What happens to your files

**Imports leave existing source files in place.** Booksing writes independent copies under `BOOKSING_BOOKDIR`. It never moves source books, replaces conflicting destination files or deletes books because of a filter. Plan disk space for the managed copies and covers. Keep an independent backup of your collection.

New copies keep accented letters in the author and title and include a content digest to distinguish editions. A missing title comes from the source filename. Downloads and the PDF viewer suggest the original filename, including its extension. Existing copies stay in place. Older index entries without a recorded original name use the managed filename until reindexed from the source.

- Identical bytes share a document ID. Distinct editions with the same title and author keep separate files.
- Malformed books get a copy in the failure directory. Size and language exclusions stay in the inbox without a library copy.
- Removing or changing an inbox file leaves previously imported editions available. There is no automatic deletion or pruning.
- Publish large incoming files by writing them under a temporary extension and renaming them when complete. The web uploader handles this staging automatically.

**Adding one book and restarting only indexes that new book** when the other sources, settings, outputs and search index are unchanged. Each scan still checks file metadata. Booksing keeps the checkpoint in `BOOKSING_BOOKDIR/.booksing-scan.json`. Preserve it and the Meilisearch data across restarts.

## Run the optional server

Use Go 1.25 or newer. The embedded web app also needs Node.js and Bun. The tested versions and measurement procedure are in [Performance](performance.md). Docker is optional if a compatible Meilisearch service is already running.

From the repository root, start a local search service and build the app.

```sh
docker run --detach --name booksing-search \
  --publish 127.0.0.1:7700:7700 \
  --volume booksing-meili-data:/meili_data \
  --env MEILI_NO_ANALYTICS=true getmeili/meilisearch:v1.6

(cd web && bun install --frozen-lockfile && bun run generate)
go build -o booksing ./cmd/booksing
./booksing serve
```

Open [Booksing](http://127.0.0.1:7132). Use **Add book** or copy files to `./import`. Booksing scans at startup, once a minute and after uploads. **Refresh** reloads search results. The server creates the three data directories when needed. Run it from the same directory on subsequent launches or use absolute paths.

The local example has no user authentication. Keep the service and search engine private. Set up access controls before allowing remote users to upload or download files.

## Configuration

| Environment variable | Default | Effect |
| --- | --- | --- |
| `BOOKSING_BINDADDRESS` | `127.0.0.1:7132` | HTTP listen address. A nonempty `PORT` overrides this and listens on all interfaces. |
| `BOOKSING_IMPORTDIR` | `./import` | Inbox. An explicitly empty value disables scanning and uploads. |
| `BOOKSING_BOOKDIR` | `./books/` | Managed books, covers and scan checkpoint. |
| `BOOKSING_FAILDIR` | `./failed` | Copies of unreadable or malformed formats that fail parsing. |
| `BOOKSING_WORKERS` | `0` | Automatic worker count, the smaller of 8 and GOMAXPROCS. Set 1–64 to override. |
| `BOOKSING_MAXSIZE` | `0` | Maximum file size in bytes. Zero removes the scan limit. HTTP uploads always have a 256 MiB ceiling. |
| `BOOKSING_ACCEPTEDLANGUAGES` | empty | Comma-separated language allowlist, for example `en,nl`. Leave empty to include books with unknown language. |
| `BOOKSING_MEILIADDRESS` | `http://localhost:7700` | Meilisearch origin. |
| `BOOKSING_MEILIINDEX` | `booksing` | Dedicated index with primary key `Hash`. Booksing manages stop words and searchable attributes. |
| `BOOKSING_MEILISECRET` | empty | API key for a protected Meilisearch service. |
| `BOOKSING_LOGLEVEL` | `info` | `debug`, `info`, `warn`, `warning` or `error`. |
| `BOOKSING_TIMEZONE` | `Europe/Amsterdam` | Time zone for the source modification time stored as `Added`. |
| `BOOKSING_WEBHOOKURL` | empty | Optional download notification target. Sends the document hash, reported identity and IPs. |

Use separate, non-nested inbox, library and failure directories. Run one importing process per library. Each writable destination needs hard-link support within its own filesystem. A read-only inbox works for directory scans. Uploads require a writable inbox.

## Upgrade and recovery

1. Back up the current files, configuration and search data. Stop other writers.
2. To keep serving an existing index, retain its library path and working directory. Legacy documents remain readable when their paths resolve inside the library.
3. For a complete rebuild, choose a **new** `BOOKSING_MEILIINDEX` and an empty, separate library directory. Populate a separate inbox with copies of all books to keep. New imports use a content digest as the ID. Reimporting legacy books into an index with title-based IDs can show both records.
4. Verify the count, several titles, covers and downloads before switching clients. Keep the old library and index available for rollback.

A new index generation, changed directory paths, changed filters or changed time zone cause a fresh scan. To force a replay after manual index edits or same-size edits that preserved timestamps, stop Booksing and move the checkpoint aside. Restart with the source files available. Replaying into an existing index leaves documents for absent sources intact.

For service installation, see the [systemd example](../includes/booksing.service) and [Kubernetes notes](../k8s/README.md). For systemd, create the `booksing` service user and group, install the binary at `/usr/local/bin/booksing` and put local overrides in `/etc/booksing.env`.
