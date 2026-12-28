# Feature opportunities

These are candidates for future work. Priorities reflect impact on collection safety, indexing cost and daily reading.

| Priority | Feature | Acceptance signal |
| --- | --- | --- |
| 2 | Change notifications for large inboxes | Newly completed files are discovered promptly. Periodic reconciliation still handles missed events and restarts. Measure filesystem calls on local and network storage. |
| 2 | Format, language and series filters | A shared URL restores the selected facets and page, including empty results. |
| 2 | Resumable reading | The comic viewer remembers the last page per device. The EPUB text reader remembers the current section. |
| 3 | Optional PDF text search | An opt-in background job extracts bounded text without delaying metadata availability. Include scanned documents in evaluation. |
| 3 | Faster solid-RAR navigation | Measure sequential and random page latency before adding a bounded cache with explicit eviction. |
