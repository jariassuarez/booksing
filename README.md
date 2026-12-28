# Booksing

Create an offline HTML library from a folder of EPUB, PDF, CBZ and CBR files. Open Booksing on Windows or Linux, choose two folders and click **Generar HTML**. The window opens in Spanish. Click **English** to switch the interface and generated pages to English. The finished library works directly from disk without a server or internet connection.

## Create a library

Download the [Windows executable](https://github.com/jariassuarez/booksing/releases/latest/download/Booksing.exe) or [Linux AppImage](https://github.com/jariassuarez/booksing/releases/latest/download/Booksing-x86_64.AppImage) and double-click it. Both target 64-bit x86 computers. On Linux, enable **Allow executing file as program** in the file properties. The desktop needs X11 or XWayland. If FUSE is unavailable, you can run `./Booksing-x86_64.AppImage --appimage-extract-and-run` instead.

1. Choose **Carpeta de entrada** (Input folder) and select the folder containing your books. Booksing scans every level of subfolders and skips symbolic links.
2. Choose **Carpeta de salida** (Output folder). Use a new or empty folder on the first run. Neither folder may contain the other.
3. Leave the reader option enabled to include EPUB text and comic pages. Click **Generar HTML** (Generate HTML) and follow progress in the window.
4. Click **Abrir biblioteca** (Open library) to open `index.html` in your browser. **Ver informe** (View report) shows the outcome for each file.

## Browse by author

The library opens on **Todos los libros** (All books). Choose **Autores** (Authors) in the top toolbar for an alphabetical directory with book counts. Search for a name or jump to its initial. Select a name to show only that author's books, ordered by title. The search box and format filter still work within that selection. Choose **Todos los libros** to return to the whole collection.

Names sort as displayed, using the language selected for the catalog. Each book appears under its indexed author credit. Missing names are grouped under **Autor desconocido** (Unknown author). For an existing library, run **Generar HTML** again with the same folders and settings to add the directory.

## Storage and output

For SMBv2 input, use a share that the operating system has already connected. On Windows choose a mapped drive or enter a UNC path such as `\\server\share\Books`. On Linux select the local mount point. Booksing accepts filesystem paths and leaves network credentials to the OS. A local output folder minimizes network traffic.

Copy the entire output folder to move the readable library. Keep the original folder paths for subsequent updates. To build the executables from source, see [Contributing](CONTRIBUTING.md).

| Output | Purpose |
| --- | --- |
| `index.html` | Search by title, author, series, publisher, ISBN or language. Filter by format. |
| `authors.html` and `authors/` | Alphabetical author directory and a separate offline page per author. |
| `pages/` | A detail page per unique book with a link to the original bytes. EPUBs include a plain-text reader, PDFs use the first page as a cover and open in the browser’s viewer and comics have page navigation. |
| `books/` | Independent book copies and covers organized by author. |
| `images/` | Local comic page images when included. |
| `report.html` | Filterable per-file results, including duplicates, excluded books and rejected files with reasons. |
| `failed/` | Copies of malformed inputs for inspection. |
| `.booksing-catalog.json` | Private generation state for incremental runs and integrity checks. Keep this file with the output. |

Every detail page has **Descargar original** (Download original) for the full book in its original format. PDF covers work even with reader pages disabled. The first PDF may take longer while the embedded renderer initializes. If a cover cannot be created, the title appears instead and the PDF remains available.

**Your originals stay in the input folder.** Booksing writes complete, independent copies and refuses to overwrite conflicting files. Exact duplicates share a catalog entry. Distinct editions with the same title remain separate. Allow space for copies, covers, text and comic images. Use a destination that supports hard links within its own filesystem. Keep an independent backup and run only one writer at a time.

## Add more books

Run the program again with the same folders. A new book gets a new page. Booksing reuses existing copies and detail pages when the relative source path, size, modification time and settings match. It still checks the directory tree and updates the catalog and report. Removed sources disappear from the listing. Existing output copies stay on disk.

Use **Comprobar integridad** (Check integrity) to verify files without changing them. If a generated file is damaged, **Reparar** (Repair) asks for confirmation before setting aside the changed output and rebuilding from verified originals.

## Optional automation

For scripts, supply both folder paths. Running without arguments opens the desktop window. The following examples use a Go build named `booksing`.

```sh
./booksing -input ./my-books -output ./library
./booksing -audit -input ./my-books -output ./library
./booksing -retry "History/Volume 2.pdf" -input ./my-books -output ./library
./booksing -repair -input ./my-books -output ./library
```

| Option | Behavior |
| --- | --- |
| `-lang es` or `-lang en` | Select Spanish (default) or English for the generated pages. This setting is independent of the language filter. |
| `-audit` | Read-only check of indexed sources, managed copies, covers, reader images, book pages, author directory, active author pages, index and report. Reports differences and exits nonzero when any are found. |
| `-repair` | Explicitly check and regenerate outputs. Changed generated files are set aside under `preserved-*`. Book-specific repairs require a verified source. |
| `-retry PATH` | Reprocess a known relative input path even when its size and timestamp match. Use the spelling shown in the report. |
| `-readers=false` | Generate a lighter catalog with metadata and download links. Skip EPUB text and individual comic images. |
| `-languages en,nl` | Limit results to matching metadata languages. By default all languages are included. |
| `-max-size BYTES` | Skip larger files. The default is unlimited. |
| `-workers N` | Choose 1–64 workers. Automatic mode uses up to 8. |

An EPUB preview follows the reading order and omits embedded scripts, original layout and illustrations. Download the original for full formatting. Unsupported or encrypted files may be rejected. For edits that preserve file size and modification time, use an audit or an explicit retry. The catalog contains book contents and the manifest includes local paths. Keep the output private.

## Optional web service

Run `./booksing serve` only if you want a shared web app with uploads and Meilisearch. See [server setup and upgrades](docs/server.md). Use separate storage for server mode and HTML exports.

## Engineering guide

- [Requirements and acceptance criteria](docs/requirements.md)
- [Import and HTTP specification](docs/specification.md)
- [Architecture decisions](docs/adr/README.md)
- [Performance and reproducible benchmarks](docs/performance.md)
- [Coding principles and verification](CONTRIBUTING.md)
- [Feature opportunities](docs/improvements.md)
- [Web development](web/README.md)

## Credits

- Patrick G created [BookBrowser](https://github.com/geek1011/BookBrowser).
- Erwin de Keijzer developed [Booksing](https://github.com/gnur/booksing).
- Juan developed the [desktop and offline library edition](https://github.com/jariassuarez/booksing).

See the [MIT license](LICENSE).
