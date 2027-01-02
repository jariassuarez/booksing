# Architecture decisions

The following decisions are accepted for the current single-writer application. Each entry describes the constraint, the choice and its operational cost.

## ADR 000 · Default to offline HTML

A personal library should open directly on disk. A shared Go generator reads two folder settings, renders escaped HTML and writes relative navigation links. The standalone manifest owns catalog metadata and artifact digests. A read-only integrity audit and explicit repair operate on that manifest. The program can reuse existing pages without a service.

Full offline readers trade extra disk space for local access. Users can disable them. The optional server shares the import and storage layers and uses its own checkpoint and search adapter.

## ADR 001 · Keep originals and publish immutable copies in server mode

Inbox files may be the operator's only copies. The importer opens them for reading, writes an exclusive temporary file on the destination filesystem, checks the byte count and publishes with a hard link. Existing files are verified by digest. SHA-256 over the source bytes identifies the document and distinguishes editions. Filenames contain a readable author and title prefix.

This requires extra disk space and hard-link support inside each destination. A metadata edit creates a new edition. Identical bytes with different names share a search ID. Workers reuse the stored path for each digest from the checkpoint or the first worker in the scan, so different filenames for an untitled book share a destination. The index retains the source basename for downloads. The operator controls retention.

## ADR 002 · Persist server work separately from search

Booksing needs fast restarts without making a network request per file. One versioned JSON checkpoint records source fingerprints and output locations. Its scope includes the index creation time and import policy. A scan publishes the checkpoint after processing results. An interrupted scan can repeat work safely because document IDs and published bytes are stable.

Each scan still visits the directory tree. Same-size changes that preserve modification time can escape detection. Manual edits to the search index need explicit reconciliation. The single checkpoint favors a simple local deployment and a single writer.

## ADR 003 · Bound parsing and confirm batches

Directory discovery streams jobs to a fixed-size pool. Workers parse, normalize and store books. A single collector deduplicates results and submits batches of up to 256 documents. It records success only after the Meilisearch task succeeds. A bounded result channel lets file work continue while the collector waits.

One slow backend can apply backpressure to the entire scan. A failed batch is retried as a unit. This bounds concurrent submissions and keeps failure handling reproducible.

## ADR 004 · Read metadata and media on demand

The EPUB reader inspects the container, referenced package and selected artwork. The PDF reader resolves document information and the page count. Embedded PDFium renders the first page from the verified copy. The comic reader lists archive members and reads individual images. Supported images retain their encoded bytes. The browser handles full PDF viewing. No extracted directory or conversion service is needed.

Standalone generation opens each distinct PDF once in PDFium to render its cover and extract requested text. The server renders only the cover. Two independent WebAssembly runtimes limit simultaneous rendering and isolate timeouts. The renderer adds to the executable size and has a one-time compilation cost. The Windows package embeds compressed PDFium and expands it on first use. Office imports read metadata and optional artwork without a document layout engine. Reading late pages in solid RAR files can be relatively expensive.

## ADR 005 · Keep search and HTTP contracts separate

The Meilisearch adapter owns keys, settings, task state and typed JSON decoding. The importer depends only on batch submission. HTTP handlers present filenames and library-relative cover paths, open files under a rooted filesystem and support byte ranges. Vue renders descriptions as text and cancels superseded searches.

The embedded UI and the API share an origin. Generated assets must exist at Go build time to ship the UI. API-only builds remain available for tests and development.

## ADR 006 · Share one generator across desktop and automation

The default Windows and Linux launch opens a Tk window. The desktop and automation entry points supply the same generation options and use the same manifest. A bounded progress channel passes the latest update to the UI thread. File processing runs in the background. The selected display language also controls the HTML templates.

The desktop uses Tk's built-in Clam theme. The folder and options panels share the same space so opening Options keeps the action buttons in place. The desktop works locally without starting a web service, and scripted builds can run without a display. The Windows build uses the GUI subsystem. Linux requires X11 or XWayland.

## ADR 007 · Generate static author pages from catalog metadata

A directory page and one page per author use relative links so the whole library stays portable. Both book grids use the same template. The selected catalog language controls sorting. A digest of the normalized credit names each page, keeping filenames stable when titles change and avoiding filename restrictions.

Each distinct author adds a file. The generator skips unchanged author pages using their recorded membership and page metadata. It builds the directory from the deduplicated book list and leaves former output files in place when an author disappears.

## ADR 008 · Link standalone catalogs to the source files

The standalone generator hashes the originals for identification and links directly to the selected source for each book. Generated thumbnails and HTML keep the default export small. EPUB and comic previews are opt-in. Originals must remain accessible. The generator prefers paths relative to each page and falls back to absolute URLs across Windows volumes. The optional server keeps its own storage to serve clients without access to the original filesystem.

The version 2 catalog retains the library name and the digest of each generated page. Restoring the two editable text fields in memory lets the generator verify the remaining HTML against that digest, including pages from version 1. This keeps changes to links or scripts subject to explicit repair.

## ADR 009 · Keep PDF page search local

PDFium extracts one page at a time. The generator stores one gzip-compressed text index per searchable PDF. Each index uses a local script containing base64 data so browsers can read it from disk without a server. The search page decompresses each selected document on demand, retaining physical page numbers for links into the source PDF.

OCR uses a local Tesseract installation and language data supplied by the user. This keeps OCR dependencies out of the desktop packages. Each page without embedded text runs in a separate process with a timeout. The process receives only the rendered page through standard input. OCR remains opt-in. Embedded text is always indexed.

## ADR 010 · Preserve source folders across deduplication

The collector records the parent folder of every accepted path, including reused receipts, before choosing one original per digest. Each book keeps a sorted list of distinct relative folders. This allows the offline shelf to count a book once under a common ancestor and still list it under every matching subfolder. The generator builds the folder directory and filter trees from the same relative paths. Each node represents one full path, keeping identically named folders in separate branches. The browser keeps shelf selections in the URL fragment. Folder membership requires no extra copies or server.


## ADR 011 · Share one local text index between search and Office previews

Each distinct Word document or Excel workbook has one compressed index. Each line contains a paragraph number or a sheet and cell address followed by normalized text. The offline reader and the content search page use these same records. The manifest tracks the index digest and remembers attempts that produced no text. Catalogs with metadata alone automatically process those Office files on the next generation. The existing PDF search URL and manifest key stay compatible with bookmarked catalogs. Keep the output private because document text is recoverable from the indexes.


## ADR 012 · Reuse the saved inventory for relocation and corrections

The catalog identifies a book by digest, keeping the parsed fields and user corrections separate. A static management page queues edits for download. Desktop and CLI apply the same JSON locally and regenerate the affected pages. This extra import step keeps browsing independent of a running service. A preferred original must belong to the same digest. Relocation checks every indexed file before refreshing links. The manifest’s first-seen dates survive renames and reappearance.

## ADR 013 · Share the EPUB text index and stage catalog publication

The EPUB reader and search consume the same compressed, paragraph-addressable text. EPUB indexing and comic extraction can be selected independently. A presentation pass establishes series membership before writing neighboring links. During generation, mutable page changes remain staged until the final publication step. Cancellation before publication can leave new content-addressed media, which later runs can reuse. The existing single-writer assumption still applies.

## ADR 014 · Keep source file actions in the desktop app

The standalone HTML remains usable without a service. Choosing Manage files launches a local tab with a random session token in its fragment through a temporary private HTML file. The desktop listens on an ephemeral IPv4 loopback port and accepts POST requests with the matching host, token and null origin. The selected desktop roots and catalog receipts determine eligible paths. Changing the folder selection, starting generation or closing Booksing ends the session.

A native confirmation precedes each move. A dedicated subdirectory beside the source allows recovery on shared drives without a system trash provider. This consumes space until manual cleanup. The single-writer assumption still applies. Generated artifacts can survive removal of their source.

## ADR 015 · Retain ownership records for optional cleanup

Generation records paths and digests when artifacts leave the active catalog. An explicit desktop cleanup can remove these after preview and verification. This adds manifest entries while keeping modified or unrelated output out of the removal list. Older untracked files require manual review.

## ADR 016 · Filter candidate documents before offline search

The search directory includes a bounded bitmap per indexed document. This costs up to 2 KiB per document before base64 encoding and lets the browser skip files lacking a required trigram. Full matching still determines every result. A single worker handles decompression and matching when supported. Loading scripts in the page preserves local file access.

## ADR 017 · Separate the command from the application packages

The desktop, automation and server entry points share one executable in `cmd/booksing`. The catalog and server packages share the importer and storage packages. The catalog can run its tests without loading Tk or the Meilisearch client.

Build tools must target `./cmd/booksing`. Go embeds files relative to their package, so the template and web directories own their asset declarations and `internal/version` owns the version file. The Windows updater recognizes executables built at both the original module root and the new command path.
