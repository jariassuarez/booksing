# Booksing

Create a small HTML catalog of your EPUB, PDF, CBZ, CBR, Word and Excel files on Windows or Linux. **Booksing links to your originals without copying the books.** Browse the catalog directly from disk and keep the input folder connected to open books. The window opens in Spanish. Choose **Opciones → English** to switch the interface and generated pages to English.

## Create a library

Download the [Windows executable](https://github.com/jariassuarez/booksing/releases/latest/download/Booksing.exe) or [Linux AppImage](https://github.com/jariassuarez/booksing/releases/latest/download/Booksing-x86_64.AppImage) and double-click it. Both target 64-bit x86 computers. For a smaller Windows download, get the [Windows ZIP](https://github.com/jariassuarez/booksing/releases/latest/download/Booksing-windows-amd64.zip) and extract `Booksing.exe` before running it. On Linux, enable **Allow executing file as program** in the file properties. The desktop needs X11 or XWayland. If FUSE is unavailable, you can run `./Booksing-x86_64.AppImage --appimage-extract-and-run` instead.

1. Choose **Carpeta de entrada** (Input folder) and select the folder containing your books. Booksing scans every level of subfolders and skips symbolic links.
2. Choose **Carpeta de salida** (Output folder). Use a new or empty folder on the first run. Neither folder may contain the other.
3. Open **Opciones** (Options) to customize the export. **Nombre de la biblioteca** (Library name) sets the header and browser tab title. Leave it blank to keep the saved name or use Booksing for a new library.
4. Booksing automatically indexes text in PDF, Word and Excel files. **Keep the output private.** Local OCR and **Save EPUB text and comic pages** are off by default. Saving comic images can use substantial disk space. Click **Generar HTML** (Generate HTML).
5. Click **Abrir biblioteca** (Open library) to open `index.html` in your browser. **Ver informe** (View report) shows the outcome for each file.

Booksing restores the last input and output folders when you reopen the app. Each dropdown keeps the ten most recent paths for that field. You can also type a path or browse for a new one. The lists are saved locally in `Booksing/folders.json` under your user configuration directory. To clear the history, close Booksing and remove that file.

**Upgrading an existing library?** Choose a new, empty output folder for the smallest export. Reusing an old folder updates the links in place and leaves previous copies and extracted images on disk. Check that the new links work and that your originals are backed up before removing any older output yourself.

## Update Booksing

Under **Options**, enable **Buscar actualizaciones en GitHub al iniciar** (Check GitHub for updates at startup). This setting is off by default and is saved for your user account. Booksing checks the [latest stable release](https://github.com/jariassuarez/booksing/releases/latest) when you enable it and each time you open the app. You can keep using the catalog offline.

If a newer version is available, choose **Yes** to download and install it. Booksing verifies the package before replacing the Windows executable or Linux AppImage. Booksing starts the new version and closes the old window. If the new program cannot start, the window stays open with instructions. If you are updating from 12.4.1 or earlier, reopen Booksing manually once. On Windows, the updater keeps the previous executable beside the new one as `Booksing.exe.previous` until the next update. To roll back, close Booksing, rename the new executable and remove the `.previous` suffix from the backup. Choose **No** to skip it for this session. Unpackaged Linux builds offer to open the release page instead. If your installation folder is read-only, download the new package manually.

## Word documents and Excel workbooks

Add `.docx`, `.xlsx`, `.xlsm` and Excel 97–2003 `.xls` files to any input folder. Booksing reads available properties such as title and author, uses the filename when the title is missing and skips Office lock files beginning with `~$`. Choose **Options → Format** to narrow the shelf to one file type. Use **Open original** to view the document or workbook in a compatible app.

Choose **Read here** to read the document text or browse nonempty cells by worksheet. Word paragraphs include text in tables. Excel results show the sheet and cell address, for example `Orders · D432`. Booksing reads saved values, including available cached formula results. Number and date formats can differ from Excel. Booksing never calculates formulas or runs macros and does not require Office. Use **Open original** for the full layout.

For an existing library, generate the HTML again with the same folders. Check the report for the number of indexed paragraphs or cells and any incomplete documents.

## Browse by folder and filter books

Choose **Carpetas** (Folders) in the top toolbar. Expand `LITERATURE`, then `BOOKS` or `EPUB`, to see the titles in each folder. Click a title to open its details. Search by folder, title or author to reveal matching branches. The grid icon next to a folder opens its books on the main shelf.

In **Options**, use the arrows to expand or collapse folders. Select a folder name to include that folder and its subfolders. For example, `LITERATURE` includes both `LITERATURE/BOOKS` and `LITERATURE/EPUB`. Choose **Root folder** for files directly inside the input folder. On a book's detail page, click any part of a folder path to browse that folder.

Combine the folder with author, format, language, publisher, series and search terms. The numbers in each list count distinct books on that shelf. In long lists, type in **Filter list** to narrow the choices, then select a value. Sort by title, author, size or page count. Use **Reset filters** to clear the selection and search. Your browser's Back button restores the shelf selection and page.

**Already have a library?** Run **Generate HTML** again with the same folders. Booksing records every source folder for each book, including duplicates. The output stays compact and the original files stay in place.

## Browse by author

The library opens on **Todos los libros** (All books). Choose **Autores** (Authors) in the top toolbar for an alphabetical directory with book counts. Search for a name or jump to its initial. Select a name to show only that author's books, ordered by title. Search and **Options** still work within that selection. Choose **Todos los libros** to return to the whole collection.

Names sort as displayed, using the language selected for the catalog. Each book appears under its indexed author credit. Missing names are grouped under **Autor desconocido** (Unknown author). For an existing library, run **Generar HTML** again with the same folders and settings to add the directory.

## Search inside PDFs, Word documents and Excel workbooks

Enter a query on the shelf to search titles and other metadata. Choose **Buscar en archivos** (Search contents) to search inside files. Your query, matching preferences, author, folder and supported format carry over. A result opens the matching PDF page in a compatible browser or highlights the paragraph or cell in the offline reader.

- By default, `cafe` matches `Café`, `café` and `Cafe`. Select **Match case and accents** to distinguish them on the shelf and in document text.
- Enable **Whole words** to keep `book` from matching `bookshelf`.
- In **Search contents**, words must occur together on a single page, in one paragraph or in one cell. Choose **Options → Exact phrase** or use quotes such as `«renovación automática»` to require consecutive words.

**OCR is off each time you start Booksing.** To include scans, install Tesseract with Spanish (`spa`) or English (`eng`) language data, or both. Booksing looks for `tesseract` on your `PATH` and also checks `%ProgramFiles%\Tesseract-OCR` on Windows. On Ubuntu, install `tesseract-ocr`, `tesseract-ocr-spa` and `tesseract-ocr-eng`. Regular PDF text indexing works without Tesseract.

Select **Options → Local OCR for scanned PDFs** in the desktop app and generate again. Recognition runs offline on pages without embedded text. Booksing indexes the recognized text and discards the page images. Processing can take time and may miss words or accents. Check the report for searchable page counts.

Search works from disk in a modern browser with gzip decompression support. **Compressed indexes contain readable document text, including values from hidden worksheets.** Keep the catalog private. Regenerating leaves unused indexes on disk. To limit an export to selected documents, use a separate input folder with only those files and a new output folder.

## Storage and output

For SMBv2 input, use a share that the operating system has already connected. On Windows choose a mapped drive or enter a UNC path such as `\\server\share\Books`. On Linux select the local mount point. Booksing accepts filesystem paths and leaves network credentials to the OS. A local output folder minimizes network traffic.

The catalog uses relative links for navigation and absolute `file:` links to the original books. Opening a book requires access to the same drive, path or share. If you move the input folder, generate a new catalog in an empty output folder. Keep the catalog private because it contains local paths. To build the executables from source, see [Contributing](CONTRIBUTING.md).

When browsing on a phone, keep the generated pages and subfolders together. A viewer that opens only `index.html` may lose access to the rest of the catalog. If you already serve the catalog over HTTP on a private network, regenerate the HTML and refresh the browser. The shelf and folder tree load nearby covers two at a time in modern browsers. Opening a web page over HTTP does not give the phone access to the computer's `file:` links. For web downloads of the originals, use the [optional server](docs/server.md).

| Output | Purpose |
| --- | --- |
| `index.html` | Search metadata, browse source folders and combine filters and sorting under Options. |
| `folders.html` | Expandable source folders with book links, branch counts and search. |
| `authors.html` and `authors/` | Alphabetical author directory and a separate offline page per author. |
| `pages/` | One detail page per unique book with a link to the original file. Optional EPUB text appears here. |
| `pdf-search.html`, `pdf-text/` and `office-text/` | Offline search and compressed text indexes with page, paragraph or cell locations. The Office reader uses the same indexes. |
| `assets/` | Shared `catalog.css` and `booksing.js` files for the offline pages. Keep these beside the catalog. |
| `covers/` | Small JPEG thumbnails, including the first page of each readable PDF. |
| `images/` | Individual comic images only when you enable the reader option. |
| `report.html` | Filterable per-file results, including duplicates, excluded books and rejected files with reasons. |
| `.booksing-catalog.json` | Private generation state for incremental runs and integrity checks. Keep this file with the output. |

On a detail page, use **Abrir original** (Open original) or **Leer PDF** (Read PDF). Your browser decides how to handle the format and may offer to download the book. The first PDF may take longer while the embedded renderer initializes. If a cover cannot be created, the title appears instead.

Exact duplicates share a catalog entry linked to the first path in report order. Distinct editions with the same title remain separate. Rejected files stay in the input folder and appear in the report. Use a destination that supports hard links within its own filesystem for publishing generated files. Keep an independent backup and run only one writer at a time.

## Add more books

Run the program again with the same folders. Booksing reuses existing metadata and detail pages when the relative source path, size, modification time and settings match. It checks the directory tree and updates the catalog and report. Removed sources disappear from the listing. If a duplicate remains, its link takes over.

To rename a library, enter a different name and generate again. Enter **Booksing** to restore the default. You can also edit the plain text inside `<title>` or the header’s `<strong>` in an individual HTML file. Those edits survive normal updates and integrity checks. Renaming the library replaces both fields across the catalog.

Under **Options**, use **Comprobar integridad** (Check integrity) to verify files without changing them. If a generated file is damaged, **Reparar** (Repair) asks for confirmation before setting aside the changed output and rebuilding from verified originals. Repair cannot restore a missing original.

## Optional automation

For scripts, supply both folder paths. Remove the former `-pdf-text` flag from scripts. PDF, Word and Excel text indexing runs automatically. Running without arguments opens the desktop window. The following examples use a Go build named `booksing`.

```sh
./booksing -input ./my-books -output ./library -name "Family library"
./booksing -audit -input ./my-books -output ./library
./booksing -retry "History/Volume 2.pdf" -input ./my-books -output ./library
./booksing -repair -input ./my-books -output ./library
```

| Option | Behavior |
| --- | --- |
| `-lang es` or `-lang en` | Select Spanish (default) or English for the generated pages. This setting is independent of the language filter. |
| `-name "Family library"` | Set the header and browser tab name on every page. Omit to keep the saved name. |
| `-audit` | Read-only check of indexed sources, thumbnails, reader images, book pages, author directory, active author pages, folder directory, shared assets, index and report. Reports integrity problems and exits nonzero when any are found. |
| `-repair` | Explicitly check and regenerate outputs. Changed generated files are set aside under `preserved-*`. Book-specific repairs require a verified source. |
| `-retry PATH` | Reprocess a known relative input path even when its size and timestamp match. Use the spelling shown in the report. |
| `-readers` | Include EPUB text and individual comic images. Off by default. |
| `-ocr` | Use locally installed Tesseract for PDF pages without embedded text. |
| `-languages en,nl` | Limit results to matching metadata languages. By default all languages are included. |
| `-max-size BYTES` | Skip larger files. The default is unlimited. |
| `-workers N` | Choose 1–64 workers. Automatic mode uses up to 8. |

An EPUB preview follows the reading order and omits embedded scripts, original layout and illustrations. Open the original for full formatting. Unsupported or encrypted files may be rejected. For edits that preserve file size and modification time, use an audit or an explicit retry.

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
