# Requirements and acceptance criteria

The default program opens a desktop window and generates an offline catalog linked to original books. Server mode is a separate, optional deployment with managed copies. Both modes share format readers, source checks and bounded discovery.

Build all three entry points into one executable from `./cmd/booksing`. Verify version reporting and command dispatch with `TestCommand`. Windows updates must recognize rollback copies built from either command path. Verify with `TestBooksingCommand`.

## Standalone acceptance

- Expose per-stage progress with remaining counts when known, including PDF and OCR work. Offer system, light and dark themes. Verify with `TestStageProgress`, `TestDesktop` and `TestCatalogBrowser`.
- Restore a selected trash entry without replacing another file. Preview obsolete generated files and require confirmation before deleting verified outputs. Check conflicts and stale previews with `TestTrashAndCleanup`.
- Keep repair within the recorded inventory and settings. Preserve source cover digests and update cached details when templates change. Verify with `TestRepairSettingsAndDetailUpgrade` and `TestCoverAndPresentationCache`.

- On Windows and Linux x86-64, first launch must display the Spanish window without a console. Options starts collapsed and contains language, library name, reader, OCR and update settings plus integrity and repair actions. An English switch changes labels and the generated pages. A background operation must leave the window responsive and prevent overlapping writes. Exercise generation, language switching, incremental updates and integrity errors with `TestDesktop`.
- Restore the last input and output paths with separate editable dropdowns of up to ten recent folders. Keep history local to the desktop user. Verify with `TestFolderHistory` and `TestDesktop`. Two folder selections must be sufficient. Default exports contain HTML, shared styles and scripts, compressed PDF and Office text indexes, small JPEG covers and a manifest. Never copy input files or rejected books. Open originals via encoded relative URLs when possible, using file URLs for different Windows drives or shares. Only save EPUB text and comic pages on request. Verify with `TestLinkedCatalog`, `TestOriginalURL`, `TestDuplicateOriginalLinks` and `TestUpgradeLinkedCatalog`.
- Index PDF, Word and Excel text automatically. Search by words or exact phrase within a selected author, format and folder. Support independent case-and-accent matching and whole words on the shelf and in document text. Show a highlighted excerpt and link to each matching physical page. Local OCR requires explicit opt-in and must work offline with local Tesseract and Spanish or English data. Preserve page numbers across blank and unrecognized pages. Check search indexes during audits and repairs. Verify with `TestPDFSearch`, `TestOptionalPDFOCR`, `TestOCROptIn` and `TestTesseractOCR`.
- Store every distinct input folder for each book, including duplicate locations. Refresh memberships on reruns and populate missing metadata from existing receipts. Show an expandable tree on the Folders page and in the folder filter. List books in each of their folders and count each book once per ancestor. A parent filter includes its subfolders. In Options, combine folder, author, format, language, publisher and series with search, sorting and pagination. Verify with `TestCatalogFolders`, `TestFolderDirectory`, `TestUpgradeFolderMetadata` and the offline browser checks in [Contributing](../CONTRIBUTING.md).
- Use one optional library name for the header and browser tab on every page. Preserve plain text edits to either field through audits and updates. Protect other page content. Verify with `TestLibraryName`, `TestManualPageText` and `TestPageEditsProtectOtherContent`.
- Keep update checks off by default and remember the desktop choice per user. Only offer newer stable releases. Wait for consent before downloading and verify the size and digest before installation. Relaunch the installed desktop package automatically. Keep the current window usable if launching fails and preserve one previous Windows executable for rollback. Verify with `TestDesktop`, `TestReleaseSelection`, `TestUpdateDownload`, `TestRestartCommand` and `TestWindowsUpdateRollback`.
- A rerun with one additional file must reuse unchanged books. Progress and per-file outcomes must distinguish indexed, duplicate, excluded and rejected sources.
- **Save a copy** must suggest the selected original's filename, including accents and the extension. Verify both the link and the name with `TestLinkedCatalog` and `TestDuplicateOriginalLinks`.
- A read-only audit must detect missing pages, missing covers and changes outside the editable labels. Explicit repair must preserve damaged output and leave sources intact.
- Open on all books. The top toolbar must link to an alphabetical author directory. An author link must show only that author's titles, without duplicates. Verify Spanish collation, navigation, incremental changes, file preservation and repair in `TestAuthorDirectory` and `TestAuthorUpdatesAndRepair`.
- Use page one as the PDF cover. Verify page selection by color, plus thumbnail migration, reuse and repair in `TestOfflineCatalog`, `TestExistingPDFCatalog` and `TestExistingPDFCheckpoint`.
- Show the matching paragraph or worksheet cell in an offline text reader. Verify metadata, text indexes, upgrade, reuse, integrity, previews, duplicates and original links with `TestOfficeCatalog`, `TestOfficeParts` and `TestOfficeTextUpgradeAndRepair`.
- Check shared files during audits and repairs. Verify that every title remains available beyond the first shelf page with `TestSharedAssets` and `TestLargeShelf`.
- Exercise EPUB, PDF, comic formats and unsafe output paths in `TestOfflineCatalog` and `TestOfflineRefusesUnsafeOutput`.

- Support moving both trees together to another mount. Explicit relocation must verify every indexed source before changing the recorded root, rejecting missing or different bytes and retaining valid text indexes. Exercise `TestPortableLibrary`.
- Expose series in numeric order, display conflicts and possible gaps, and refresh neighboring links on removal. EPUB search is opt-in and separate from comic pages. It must open the selected paragraph and share an audited index with the reader. Verify `TestEPUBTextAndSeries`.
- Open the containing folder of a selected source. Require desktop confirmation to move a verified individual file into recoverable storage. Refresh duplicates and omit trashed items from scans. Verify with `TestManageOriginals` and `TestFileSession`.
- Show all identical paths and estimate extra bytes. Distinguish matching title and author or ISBN from identical content. Corrections, preferred paths, aliases and replacement covers must survive normal updates and support reset without modifying input files. Verify `TestCatalogCorrections`.
- Preserve first-seen dates across renames. Distinguish additions, replacements, removals, new copies and failed imports. Allow exclusions, retries and cancellation before publication. Verify `TestChangeReportAndCancel`.
- On reopening, restore the selected output profile and offer direct opening. Keep OCR opt-in, display all audit issues and lock out overlapping work. Verify `TestDesktop` on a display.

## Shared importer and server behavior

| ID | Requirement | Acceptance check |
| --- | --- | --- |
| R1 | Preserve existing source bytes and paths during every import outcome. | Successful, rejected, duplicate, malformed and conflicting files remain in the inbox. `TestPoliciesAndInvalidFilesPreserveOriginals` and `TestDestinationConflictNeverOverwrites` |
| R2 | Publish only complete files and retain distinct editions. | A short or failed copy leaves no final file. Equal titles with different bytes yield two IDs. `TestStorageFailureCleansTemporaryFile` and `TestSameTitleDifferentEditions` |
| R3 | Discover supported regular files recursively, ignoring filename case and symlinks. | A nested uppercase EPUB imports once. A symlink and unrelated text file are ignored. `TestRestartAddsOnlyNewBook` and `TestPoliciesAndInvalidFilesPreserveOriginals` |
| R4 | Skip unchanged work across scans and restarts. | A new source causes one submission after restart. A further scan issues none. Recreating the index replays the sources. `TestRestartAddsOnlyNewBook` |
| R5 | Limit concurrent work and submit complete batches. | One fixed pool processes a scan. A rejection at the end cannot strand a partial batch. `TestBatchFlushAfterRejection` |
| R6 | Confirm successful indexing before recording completion. | A rejected task leaves all affected inputs retryable, including duplicates. `TestRetriesOnlyFailedWork` and `TestMeiliImport` |
| R7 | Support EPUB, PDF, CBZ, CBR, DOCX, XLS, XLSX and XLSM throughout upload, indexing, search and download. | All eight downloads match the input bytes. PDF byte ranges and comic page order work. `TestUploadAndRead` |
| R8 | Return meaningful API failures and keep the service responsive. | Invalid pagination, missing IDs, disabled uploads, excessive sizes and backend outages have distinct HTTP responses. `TestAPIErrors` |
| R9 | Keep the collection and search service recoverable. | Refuse overlapping roots or an unrecognized checkpoint. Rebuild into a separate index without deleting the old one. `TestRejectOverlappingRoots` and `TestCheckpointProtection` |
| R10 | Preserve Unicode letters in managed filenames and suggest the source basename on download. | Long names remain valid UTF-8. Identical untitled books share a copy. `TestUnicodeBookPath`, `TestOneCopyForIdenticalUntitledFiles`, `TestConcurrentUntitledCopies`, `TestUploadAndRead` and `TestDownloadLegacyBook` |

## Operating assumptions

- Go 1.25 or newer provides rooted filesystem operations. A working time zone database must contain the configured zone.
- Use one writer per managed library. The source and output filesystems can differ. The application needs permission to write, synchronize and hard-link temporary files within each writable destination.
- In server mode the configured search service must support the index, settings, document, stats, search and task APIs used by the pinned Go client. The live test uses Meilisearch v1.6.
- Source paths, sizes and modification times identify unchanged inputs. A file producer should close a file before publishing its final name.
- The standalone catalog searches metadata, PDF, Word and Excel text, and optional EPUB text. The optional server searches metadata. DRM removal, multi-volume archives, automatic source deletion and per-user authorization are outside the current feature set.

## Release verification

Run the [contributor checks](../CONTRIBUTING.md). Use a disposable service for integration tests. Confirm the [benchmark workload and result counts](performance.md) whenever the importer, storage, format parsers, search adapter or measurement harness changes. Retain the workload definitions alongside any published results.
