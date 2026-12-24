# Faro storage audit

[Operator guide, upgrade and rollback](storage.md) · [Read-only SQL](../tools/storage-audit.sql) · [Workload](../internal/querylog/storage_test.go)

## Findings

The operator reported about 22 GB under `/config`, including 13 GB in `faro.db`, 8.1 GB in migration snapshots, 1.1 GB in the WAL, 113 MB in generated DNS files, 32 MB in icons and 21 MB in logs. These rounded measurements may differ from file lengths. No production instance or database was accessed. The three supplied snapshot sizes sum to roughly 8.3 GB. File sizes alone cannot establish how much can safely be released.

| Source | Evidence and response |
| --- | --- |
| Migration snapshots | [Migration code](../internal/db/migrations.go) made a full SQLite online backup before changing schema and verified it, with no age, count or byte limit. Snapshots include allocated free pages. [Retention](../internal/db/migration_backups.go) now walks the chain of completed upgrades from both the status file and live ledger, using read-only metadata from the snapshots. It requires a strict filename, matching path, schema version and regular file. Unknown files, interrupted and failed attempts and the latest recovery point are protected. Cleanup runs oldest first after success and during maintenance. A gap, a moved mount or manual removal in the middle of a chain can leave older items protected. Archive these offline. |
| DNS history | [The tailer](../internal/querylog/querylog.go) commits up to 256 records and the cursor in one transaction. It stores one historical decision per request. The message, upstream and response code were also in JSON. New writes retain the typed columns, exact capture time, confidence and rule provenance. [API reads](../internal/api/handlers/database.go) restore the repeated fields. Legacy rows remain readable. Identical lookups can be legitimate separate requests. No blind deduplication was performed. |
| Indexes | The base schema, history indexes and later migrations created 17 DNS indexes. Four are prefixes of other indexes. Fresh databases omit the standalone domain, client IP, action and device/time indexes. The remaining domain/time, client/time, action/time and device/time/id indexes handle their lookups. Existing databases have a confirmed opt-in action. Timestamp ordering and dashboard covering indexes remain. No forced table rewrite or mandatory schema upgrade. |
| History lifecycle | The old manager ran at startup and every six hours, deleted in groups of 5,000 and scanned history for status before and after cleanup. It pruned queries, events and old notifications. This establishes the intended schedule, not whether production completed it. The new [manager](../internal/retention/manager.go) reports results, backs off after failures, and continues backlogs. [Cleanup](../internal/retention/cleanup.go) uses 512-row transactions with a 5 ms yield. Scheduled passes cap each table at 64 batches. Automatic work refuses unreadable policies. The global notification marker survives. Expired sessions, troubleshooting entries more than a day past expiry and stale negative icon cache rows are also pruned. |
| Analytics and devices | Dashboard totals and charts are calculated from raw rows. There is no separate growing statistics table. Device names, identifiers, address history, assignments and classifications support stable identity and configuration. Removing them based on age risks reassigning protections. They remain intact. UniFi replaces old site snapshots on successful sync and redundancy prunes old revisions. Monitor growth from high client churn or failed syncs with the SQL report. |
| Caches and staging | The default raw buffer rotates at 10 MiB plus two copies. Docker logs have separate limits. The optional icon cache formerly had a per-file size limit only. Maintenance retains approximately 64 MiB of recent referenced icons, removing up to 1,024 eligible rows per pass. It never trusts arbitrary paths from the database. Crash leftovers, unknown icons, failed database copies and foreign files require offline inspection. Temporary backup and DNS staging directories are cleaned on normal completion. Portable exports now check the existing 4 GiB limit before copying. Backup, restore, large blocklist and generated file operations check working space. |

## Database and WAL behavior

SQLite stores live and reusable pages in the same file. The freelist is reusable by later writes. Reclaiming blocks from the filesystem usually requires a rewrite. Enabling incremental vacuum on an existing database with no pointer map also needs a rebuild. Faro avoids both an automatic full rewrite and ongoing page relocation. Use the separate, space-checked compaction control only when file shrinkage is necessary. [SQLite vacuum documentation](https://sqlite.org/lang_vacuum.html) · [Auto-vacuum modes](https://sqlite.org/pragma.html#pragma_auto_vacuum)

The existing four-connection pool used WAL, immediate write transactions and a five-second busy timeout. A large import, bulk delete, concurrent backup or overlapping readers can retain frames. A large WAL can also be a previously checkpointed allocation. The 1.1 GB observation cannot distinguish these cases. A pinned-reader test reproduced pending frames and showed successful truncation after the reader released its transaction. No production reader was identified.

- Faro explicitly sets a 1,000-page auto-checkpoint and 16 MiB journal size limit on each writable connection. This limit applies at a safe reset. A minute monitor requests passive checkpoints, then attempts a zero-busy-timeout truncate above 32 MiB when caught up. Cleanup rechecks between groups of batches and defers at a busy 128 MiB WAL. It does not unlink live SQLite files.
- A backlog or busy checkpoint persisting across samples for a minute raises a suspected stall. At 128 MiB with a persistent stall, history ingestion pauses. This is indirect reader detection. It does not identify a statement, process or exact transaction age. An active transaction or a rapid burst can exceed these thresholds. Disk checks cannot reserve blocks against other processes.
- The Go SQLite driver was updated from 1.14.24 to 1.14.55, bundling SQLite 3.55.0 with the concurrent WAL-reset fix. See [SQLite WAL and checkpoint starvation](https://sqlite.org/wal.html) and [checkpoint and size limit semantics](https://sqlite.org/pragma.html#pragma_wal_checkpoint).

## Measurements

Windows amd64, local disposable SQLite files, Go 1.27.4, CGO. Baseline from the pre-storage workspace at revision `97d2f4d` and the updated implementation on the same machine. These are individual runs, sensitive to load and caching. The final diagnostic build enabled SQLite DBSTAT. Both runs used the actual ingestion path for 102,400 synthetic requests with 64 clients, 2,048 domains, three types and 75% upstream responses. Requests were spaced 11 seconds apart starting 14 days ago and replayed without real-time waits. The seven-day cleanup removed 54,984 rows in each reported run. The dataset is deliberately repetitive and excludes a production-sized blocklist. Lookups are warm means over 500 executions. The blocked-range lookup was empty.

| Measurement | Before | After |
| --- | ---: | ---: |
| DNS indexes | 17 | 13 |
| Database growth, bytes | 115,245,056 | 92,758,016 |
| Growth per request, bytes | 1,125.44 | 905.84 |
| Decision JSON payload, bytes | 20,275,200 | 10,956,800 |
| Ingestion including final checkpoint | 16.854 s | 15.050 s |
| Largest WAL sampled after a batch, bytes | 8,384,232 | 7,036,992 |
| Latest 50 IDs | 9.299 µs | 7.279 µs |
| Count by domain | 6.203 µs | 6.155 µs |
| Count by client | 27.827 µs | 27.844 µs |
| Blocked range count | 6.161 µs | 5.085 µs |
| Prune duration | 2.465 s | 4.869 s |
| WAL after pruning, bytes | 20,554,712 | 8,095,832 |
| Main file before and after pruning, bytes | 115,720,192 | 93,216,768 |
| Freelist after pruning, bytes | 55,332,864 | 44,994,560 |
| Compaction including second prune and checkpoint | 0.395 s | 0.330 s |
| Final main file, bytes | 49,152,000 | 39,174,144 |
| Measured main file shrinkage after compaction, bytes | 66,568,192 | 54,042,624 |

Growth fell 19.5% in this workload. Pruning took about twice as long while leaving a 60.6% smaller WAL. The main file did not shrink during pruning. File-length changes exclude filesystem snapshots, allocation rounding and external processes. The portable benchmark measures ingestion and database lookups, not DNS latency.

DBSTAT on the updated fixture attributed 30,040,064 bytes to the DNS table and 62,758,912 bytes to its 13 indexes. The largest were activity ordering (7,626,752), traffic (6,270,976), domain/action/time (6,221,824) and domain/time (5,283,840). Configuration, blocklist and identity sizes depend on installation. Use the report below to rank the actual tables.

## Alternatives evaluated

- **Compression.** Fast gzip produced 6,274,108 bytes from the 39,174,144-byte compacted synthetic image in 75 ms with output discarded. This does not measure NAS throughput or actual migration backups. Automatic compression would break direct SQLite inspection and require additional staging space during recovery. Keep directly readable snapshots. Compress independent offline copies if desired and validate extraction.
- **Interning repeated domains, addresses and query types.** This can reduce payloads. Existing domain and client filters use indexed text and stable device IDs already exist. Dictionaries would require migration, joins, orphan management and additional indexes. The measured lower-risk change avoids a full rewrite of a large installation.
- **Long-term rollups.** Daily counts by result and source would be compact but cannot answer arbitrary domain, client and timezone drill-downs. A separate dataset would extend data lifetime. No new aggregate history is retained beyond the user's chosen policy. A future opt-in design should record its own timezone, expiry and incomplete-day markers.

## Reproduce and diagnose

Use a private, consistent offline copy on a volume with working space. Keep the original backup untouched. The report returns aggregate counts and schema names. It can read every page and use temporary space. Use a recent SQLite shell with DBSTAT enabled. Never leave a full scan running against the live writer.

```sh
sqlite3 -readonly -header -column /path/to/offline-copy/faro.db < tools/storage-audit.sql
FARO_STORAGE_BENCH=1 go test -tags sqlite_dbstat -count=1 -v ./internal/querylog -run '^TestStorageWorkload$'
```

The workload creates and removes its own database. To repeat the baseline, copy only `internal/querylog/storage_test.go` to a separate copy of the original source and run the same test without the DBSTAT tag. The older driver skips object ranking. Timing and the boundary row can vary.

For a production investigation, compare the settings, oldest retained timestamps, table sizes and freelist with multiple Health & data samples. Check container uptime, paused history, prior cleanup errors, open external readers and recent large blocklist refreshes. A copy cannot reproduce active reader locks. Keep a separate record of filesystem free space and the WAL size before stopping the original server.

## Validation and limits

The Go suite covers migration failures, interrupted restore, missing mounts, read-only paths, archive ownership, retention budgets, pinned readers, reserve and pause recovery, concurrent DNS ingestion, cleanup with configuration writes, policy previews and upgrade preferences. Frontend tests cover forecast and cleanup formatting. Headless Edge exercised cancellation, independent retention values, cleanup, compaction review and protection of the latest snapshot at 320, 375, 768 and 1,440 pixels. The tests used an isolated API and simulated DNS reload. Physical NAS outages, abrupt power loss, real ARM storage performance, the production volume and live DNS throughput were not tested.
