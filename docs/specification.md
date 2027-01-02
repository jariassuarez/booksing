# Standalone generation and server API

Build the single executable with `go build -o booksing ./cmd/booksing`. The command selects desktop, catalog automation or server mode. Both version flags print the value embedded from `internal/version/VERSION`.

## Standalone generation

With no arguments, Booksing opens the desktop window (initially Spanish). The main view contains the input and output folders and generation, library and report buttons. The collapsed Options menu holds the language switch, library name, reader previews, local OCR, update checks, integrity check and repair. Generate, check and repair run one at a time. Repair requires confirmation in the window. An output selection enables links to the existing library and report without a scan. Selecting a known output restores the input, display language, name, reader choices and exclusions from its most recent successful profile. OCR starts disabled. A failed integrity check opens the full issue list.

The desktop reads the system theme at startup and saves manual overrides in `folders.json`. Browser theme preferences are independent. The desktop and CLI (`-progress`) report stage counts, current titles and PDF page progress. Discovery has no fixed total. Publication includes the final manifest write.

The editable folder dropdowns restore the first entries of separate input and output histories. Browsing, selecting, starting work and closing save the ten most recent nonempty absolute paths per field to `Booksing/folders.json` in the user configuration directory. Startup does not probe network drives. The CLI uses explicit paths independently.

Desktop update checks are opt-in. The empty marker `Booksing/check-for-updates` in the user's configuration directory enables a background query to the latest GitHub release of `jariassuarez/booksing` at startup and when first selected. Disabling checks cancels pending requests. Only a higher stable semantic version prompts the user, and only while the UI is idle. CLI and server modes never check.

With confirmation, the desktop downloads the matching Windows executable or Linux AppImage over HTTPS. It checks the byte count and SHA-256 against GitHub release metadata before replacing the program. On Windows, the updater keeps the previous executable with a `.previous` suffix for rollback until the next update. The desktop starts the verified replacement before closing its window. A failed installation or launch leaves the current window usable. An AppImage running in extraction mode relaunches in that mode. Unpackaged builds can open the release page with confirmation.

Automation accepts both `-input` and `-output` together. The `-lang` option selects the generated page language. The library name (`-name`) appears as escaped text in each header and after the page title in the browser tab. A blank name reuses the saved setting, defaulting to Booksing.

The generator streams each new accepted file through SHA-256 without staging or copying its contents. It records rejections in the report. Each distinct digest gets one page under `pages/`. Navigation uses relative links. Each original URL is relative to the containing HTML page, encoded for spaces, literal percent signs, fragment delimiters and non-ASCII names. When Windows has no relative path between volumes, an absolute `file:` URL uses a drive path or UNC authority. A preferred copy takes precedence over the first available path in report order. The generator refreshes detail pages when the relative root changes.

**Save a copy** uses the same URL as **Open original**. The download attribute contains the selected source's basename with its original spelling and extension. The browser handles the transfer when the reader clicks the link.

`-relocate` verifies every accepted relative path by SHA-256 at the new input root before switching roots and updating file stamps. It republishes the saved inventory without a scan. `-apply FILE` also republishes the current inventory, loading a version 1 edits JSON file exported from Manage. Both modes retain the language, stored text indexes and images. A normal generation discovers new files. Repeated `-exclude` arguments skip complete relative subtrees during discovery. `-retry-rejected` bypasses saved rejected receipts.

Each version 2 book entry contains `Folders`, the sorted, distinct parent directories of every accepted source with that digest. Paths are relative to the input folder, use slash separators and use `.` for files at the root. Rebuilding an existing version 2 catalog derives this field from current receipts, including cached duplicates. Folder changes refresh the affected detail page, author shelf and search listings. Folder links on the detail page select the corresponding path in the main shelf.

**Options** on the shelf combines exact selections for folder, author, format, language, publisher and series with keyword search. **Match case and accents** uses the displayed text with canonical Unicode normalization. **Whole words** requires word boundaries. Both options start unchecked. Expanding a branch reveals nested folders without changing the selection. Selecting a folder includes its descendants at directory boundaries. Root matches direct files only. Counts reflect distinct books on the page's full shelf. Sorting by title, author, file size, page count, first discovery or series and volume precedes pagination into 36 books per page. The fragment stores nonempty selections, query, sort and page. Reset clears them. The content search link carries the query, folder, author, supported format and matching settings.

**Folders** opens `folders.html`. Each branch lists its child folders and direct books in alphabetical order. The count includes distinct books in the full subtree. Searching by folder path, title or author reveals matching branches. Each book links to its detail page. Each folder links to the filtered shelf. The manifest tracks the directory for integrity checks and repair. Generating over an earlier catalog refreshes the toolbar on existing book pages.

**Series** opens `series.html`, with numerical ordering and unnumbered titles last. Positive whole-number gaps are reported only between known numbers. Repeated numbers are flagged. Neighbor links on detail pages advance to the adjacent distinct numbered volume.

**Manage** opens `manage.html`. Identical copies share a digest. Matching ISBN or normalized title and author suggests a possible edition and does not change book identity. The manager lists paths, extra bytes, suspect metadata and corrections. A downloaded JSON file holds queued edits by book digest and an author alias map. Imports reject unknown digests, preferred paths outside that digest, unreadable cover images and alias cycles. Covers become bounded JPEG thumbnails. Resetting an edit restores parsed metadata while retaining applicable aliases.

**Manage files** starts a temporary desktop session bound to the selected folders. The local browser tab can ask the desktop to open the parent folder or move one indexed file into `.booksing-trash/<unique directory>/` under that parent. The desktop asks for confirmation, checks the receipt and content digest and stages the catalog update before moving the file. The remaining copies determine the new primary path and folder list. Removing the last path retires the book. Scans skip `.booksing-trash`. A publication error after the move reports the recovery path. Ordinary static browsing provides a directory link without file deletion.

**Trash** scans the selected input tree for regular files in Booksing recovery slots. After confirmation the desktop links the selected file exclusively at its former path before removing the trash entry. **Clean library** previews retired artifacts with known paths and matching digests. Cleanup checks the manifest, file identities and digests again after confirmation and preserves untracked files.

The toolbar opens on **All books**. **Authors** opens `authors.html`, with links to static files in `authors/`. Each author page keeps the main shelf's title search, filtering and pagination. Spanish and English sorting use the selected catalog locale. Author names use the indexed display order. Case folding, whitespace normalization and Unicode normalization group equivalent spellings. Distinct accents remain separate names. Each page contains unique books in title order.

A rerun can build the directory using cached metadata. An author page is reused if it exists and the version, library name, language, display name, ordered book hashes and detail digests match. Names with no remaining books disappear from the directory. Old files remain on disk and the manifest retains their digests to protect edits if a name returns. The integrity check covers the directory and all active author pages.

The version 2 manifest records the input root, library name, interface language, book language filter, size limit, reader setting, source fingerprints, normalized metadata and generated file digests. Normal scans reuse matching receipts. Renaming refreshes the pages using cached metadata. Changing the size or language filter invalidates scan receipts. The display language and comic preview setting allow metadata reuse. A fingerprint of the shared layout and filter templates controls reuse of detail pages and author shelves. Repair restores the saved policy and reader settings and limits discovery to recorded paths, including for catalogs that predate saved exclusions. The manifest retains first-seen times, preferred paths, parsed values for corrected metadata, author aliases, replacement thumbnails, active series and management page digests, and retired book dates and detail digests. The report compares inventories by path and digest. New bytes at an indexed path count as an update. A simple rename preserves identity. Cancellation discards staged page changes. Once final publication begins it runs to completion, publishing files individually. A file I/O failure appears in the window or causes a nonzero exit code in automation.

Generating over a version 1 catalog rebuilds links from the original folder and leaves old book copies, rejected files and unused images in place. Use a fresh output folder to minimize storage or retain a separate version 1 catalog for rollback. Older releases require a separate output folder after migration.

The generator owns and verifies `assets/catalog.css` and `assets/booksing.js`. The first run with an older catalog updates the page links using saved metadata. The shelf renders the first 36 cards and carries the remaining searchable metadata as escaped JSON. The browser builds later cards on demand. Folder book rows stay in templates until expansion or search. On HTTP, browsers with IntersectionObserver request at most two nearby shelf or folder covers at a time. Local files use native lazy loading.

Default exports contain HTML, shared assets, PDF and Office search data, the manifest and JPEG thumbnails in `covers/`. EPUB, Office and comic covers fit within 300 × 400 pixels. PDF covers fit within 480 × 640. With `-epub-text` or `-readers`, EPUB text is extracted in spine order with a maximum of 2,048 items, 4 MiB per chapter and 32 MiB of chapter input per book. The output index is capped at 250,000 paragraphs and 32 MiB before compression. Each line contains a spine position, optional chapter heading and normalized paragraph. The reader and search use the same local `epub-text/` index. Either `-comic-pages` or `-readers` writes individual comic images. The original link remains available when a preview is unavailable.

The audit compares each indexed source and generated artifact against recorded SHA-256 digests. For edited HTML, Booksing restores the generated title and header text in memory and checks the full digest. Only plain text edits to these two fields pass. Updates retain them until the library is renamed. Audit is read-only unless repair is explicitly requested. Untracked files, exclusions and rejections are outside the digest audit. Retry bypasses a selected source fingerprint. See [CLI options](../README.md#optional-automation).

### Offline document search

PDFium extracts embedded text by physical page. Each index covers up to 20,000 pages and 32 MiB of normalized text per PDF, with a limit of 524,288 embedded characters per page. Whitespace becomes a single space. Missing text leaves an empty entry. Extraction problems and the number of searchable pages appear in the report.

PDF and Office text indexing runs automatically. EPUB indexing is opt-in. Local OCR starts disabled and can be requested with `-ocr`. Booksing checks for Tesseract only when OCR is enabled. It searches `PATH` and, on Windows, `%ProgramFiles%\Tesseract-OCR`. It uses the installed Spanish and English data, prioritizing the interface language. At least one of these languages is required. The ordered language codes form part of the PDF index key. Each page without embedded text is rendered to a PNG up to 2,000 × 2,400 pixels and passed to Tesseract through standard input. Each process has a 45-second timeout and a 1 MiB output limit.

The generator reads Word body paragraphs, including table paragraphs, and Excel worksheet cells. It joins formatting runs, resolves shared and inline strings and retains stored formula results when present. It skips external relationships, unused shared strings and macro code. Excel results use raw values without applying styles. Hidden worksheet cells can appear in the index. Office extraction is limited to two concurrent documents, 64 MiB of uncompressed input parts or BIFF stream per document, 32 MiB of indexed text, 250,000 entries, 250,000 shared strings, 4,096 sheets and 512 KiB per value. The report flags partial extraction. Empty documents retain their original links and a record of the attempt.

Each document has a compact bitmap of folded ASCII letter and digit trigrams. Missing bits let the browser skip impossible documents. Collisions, short terms and unsupported characters fall through to full matching. Existing compressed indexes can supply the bitmap on regeneration. Where available, a Web Worker decompresses candidate documents and returns matching excerpts. The fallback runs the same matching logic on the page.

The main shelf links to `pdf-search.html` for all document formats. The browser applies author, folder and format filters before reading individual compressed scripts from `pdf-text/`, `epub-text/` and `office-text/`. Unquoted terms must occur in the same page, paragraph or cell. Exact phrases require consecutive words. Results show highlighted excerpts in groups of 50. PDF links append `#page=N` to the encoded original URL. External PDF viewers may ignore the page fragment. EPUB and Office links use `#item=N` on the detail page. The reader loads the same compressed text on demand and shows up to 100 entries at a time.

The manifest records the PDF mode and active text files. Switching modes refreshes PDF pages independently of other formats. The search page and active index files participate in audit and repair. Text indexes can contain sensitive information even after a source disappears. Use a new export folder to exclude previously indexed content.

## Optional server

### Import lifecycle

1. Resolve the configured directories and reject overlap. Initialize the Meilisearch index, verify its `Hash` primary key and wait for any settings task. Load the versioned checkpoint.
2. Walk regular files with case-insensitive extensions `.epub`, `.pdf`, `.cbz`, `.cbr`, `.docx`, `.xlsx`, `.xlsm` and `.xls`. Skip Office lock files beginning with `~$`. One loop serializes startup, one-minute ticks and coalesced upload signals. It ignores provisional `.tmp` files.
3. Match a checkpoint entry by relative source path, byte length and nanosecond modification time. Check the managed book or failed copy for expected size and any recorded cover for existence. An unchanged exclusion requires no output. Both modes revisit older PDF receipts without a cover once. Unavailable previews are recorded to avoid repeated rendering on unchanged scans.
4. Reject excessive size before opening the book. Read metadata and optional artwork, normalize language and apply the configured allowlist. A nonempty allowlist excludes unknown languages unless it includes an empty entry.
5. Copy the file to an exclusive temporary path while hashing it. Verify the byte count, sync and close it. Check that the open source and current path still identify the same file with the observed size and modification time. Publish with a hard link, then unlink the temporary name. Reuse an existing regular file only after verifying its digest.
6. Send up to 256 unique documents per batch. A single collector waits for confirmation while workers can fill a bounded result queue. Task polling starts at 10 ms and backs off to 1 s. The polling deadline is five minutes with a 30 s client timeout per request.
7. Save the next checkpoint by replacing the application-owned `.booksing-scan.json` atomically. The scope includes the three directories, server address, index name and creation time, language and size policies and time zone. Configuration values contribute to a digest. The checkpoint stores no API key or webhook URL.

| Outcome | Managed output | Next scan |
| --- | --- | --- |
| Accepted | Author directory, descriptive stem, SHA-256 digest and extension, plus any cover | Skip once Meilisearch confirms success |
| Identical content | One search ID for that digest | Skip recorded sources |
| Filtered | No library copy | Reconsider if the source or filter changes |
| Invalid format | Copy named by digest and extension in the failure directory | Reconsider if the source changes or the failed copy is missing |
| Source change during copy, write conflict or I/O error | No replacement of existing files | Retry |
| Failed, canceled or timed-out indexing task | Completed copies remain available for reuse | Resubmit on a later scan |

The managed author and title each use up to 75 UTF-8 bytes, ending at a character boundary. Booksing normalizes these components to NFC and retains Unicode letters, marks, numbers and hyphens. Spaces become underscores. The original basename is stored separately for downloads.

An interruption may leave an ignored temporary file or a complete copy without a receipt. Replaying the same bytes uses the same ID. The checkpoint accelerates scans and does not replace backups. A scan does not hash unchanged contents or audit individual Meilisearch documents. Later edits that preserve size and timestamp, manual document removal and missing source files require operator attention.

## Format rules

- EPUB reads the first root package in `META-INF/container.xml`, the first title, creator, language, publisher and description, a validated ISBN, publication date, Calibre or EPUB 3 series and referenced cover. Limits are 256 KiB for the container and 4 MiB for the package. Missing or unsupported artwork leaves the book readable.
- PDF reads the document information dictionary, catalog language and page count. The current reader accepts PDF 1.0–1.7 headers and needs a readable page tree. The server renders the first page of the verified copy as a JPEG fitted to 480 × 640 pixels, preserving aspect ratio. Rendering runs locally with at most two workers, each limited to 128 MiB of WebAssembly memory and a 20-second execution timer. Compiled renderer code can be cached in the user cache directory. An unavailable preview or a PDF larger than the renderer’s 32-bit file range leaves a title card and a link to the PDF. Password prompts are unsupported.
- DOCX, XLSX and XLSM use ZIP. The reader checks the package manifest and the start of the main document or workbook XML. Core and application properties are limited to 512 KiB each. The reader uses title, creator, language, description or subject, company, a positive Word page count and a supported packaged thumbnail when available.
- XLS uses a compound file with a BIFF workbook stream. Up to 512 KiB of summary properties supply the title, author and comments or subject. The standalone reader also indexes BIFF8 cells. The optional server uses metadata for search and serves the original download. Booksing never opens embedded objects, calculates formulas or executes macros.
- CBZ uses ZIP. CBR uses a single RAR volume with a 32 MiB dictionary limit. Page candidates are regular JPEG, PNG, GIF or WebP files sorted in numeric filename order. The first page must be readable. Subsequent pages are checked on demand. Up to 10,000 pages and 1 MiB of optional `ComicInfo.xml` are supported. Solid RAR files can require reading preceding entries for each page.
- Artwork and comic pages are limited to 16 MiB per entry and 40 million pixels. The server checks image headers and preserves the encoded bytes. Header validation cannot guarantee every pixel decodes.
- The filename stem supplies a missing title and `Unknown` supplies a missing author. Searchable fields in priority order are `Title`, `Author`, `Series`, `ISBN`, `Publisher`, `Language`, `Format` and `Description`. `Added` comes from the source modification time.

## HTTP API

All endpoints are relative to the configured origin. Encode query values. GET endpoints also support HEAD.

| Route | Request | Successful response |
| --- | --- | --- |
| `GET /api/count` | None | JSON with `total`, the indexed document count |
| `GET /api/search` | Optional `q` for text, `l` for 1–100 results, `o` for nonnegative offset | JSON with `Items` and the estimated `Total`. Defaults are an empty query, 9 results and offset 0. |
| `GET /api/cover` | `file` from the relative `CoverPath` | Image bytes |
| `GET /api/download` | `hash` from the document | Attachment with format-specific content type and byte ranges |
| `GET /api/read` | `hash` for a PDF, or `hash` and one-based `page` for a comic | Inline PDF with byte ranges or one page image |
| `POST /api/add` | Multipart field `uploadFile` | HTTP 202 and `SUCCESS` once safely queued. Parsing and indexing happen asynchronously. |

A search item contains `Hash`, `Format`, `Pages`, `Title`, `Author`, `Language`, `Description`, `Added`, `Path`, `Size`, `HasCover`, `CoverPath`, `Publisher`, `ISBN`, `Series`, `PublishDate` and `SeriesIndex`. Search results in `Path`, attachment downloads and inline PDFs use the indexed source filename. If that name is unavailable or invalid, they use the managed basename. An empty result has `Items: []`. Meilisearch limits deep pagination and may estimate totals.

An upload must match the extension's signature. A ZIP without an extension is treated as EPUB. The smaller of 256 MiB and any positive configured file limit applies, with 1 MiB of extra request overhead permitted. The inbox path is `uploads/<digest>/<filename>`.

Malformed parameters return 400, missing books or pages 404, excessive uploads 413, unsupported formats 415 and unreadable comic pages 422. Search failures return 502 and disabled uploads return 503. A failed file write returns 500.

When configured, a download GET starts a best-effort JSON POST containing `IPs`, `User` and `Hash`. The delivery timeout is ten seconds. Identity headers are attribution data. Access control belongs at the service boundary.
