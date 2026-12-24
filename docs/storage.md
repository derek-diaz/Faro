# Manage history and storage

[All guides](README.md) · [Backups](backup-restore.md) · [Storage audit and benchmarks](storage-audit.md)

Open **Settings → Health & data**. Refresh health after making changes. Overview also reports storage pressure and pauses.

## If the disk is nearly full

1. **Do not start compaction or another export.** Check the host filesystem, Docker quota and any separate backup mount. Free space outside Faro or expand the volume first. Never unlink a live SQLite database, WAL, SHM or journal. Leave `faro-upgrade.json`, failed images and migration snapshots in place during recovery.
2. Arrange alternate DNS before stopping the server. Make a [complete folder copy](backup-restore.md#make-a-complete-folder-copy) to a **different filesystem with enough room**. Copy separately mounted migration storage as well. Check the copy and test recovery in isolation. Exporting a portable backup is limited to 4 GiB of database pages. A 13 GB database requires the complete-copy route.
3. Review **Migration backups**. Start with the oldest verified historical file. Compare its name, time and size against the copy before confirming removal. The latest recovery point and unverified files are protected. An archive removed on another filesystem frees space there. Files on snapshots or copy-on-write storage may still occupy physical blocks.
4. Choose **Preview cleanup** to see which records and backups qualify under saved limits. Confirm only if you accept the loss. Automatic work runs in batches, so a backlog can take several passes. **One-time history cleanup** overrides both history ages for one run. It leaves automatic limits unchanged. A canceled or failed request may have committed earlier batches. Refresh before retrying.
5. Prefer letting SQLite reuse freed pages. If there is enough headroom, **Review redundant indexes** can reduce future writes on older databases. This operation requires room for up to another database plus the reserve. Afterward, check reusable pages again.
6. Only if the file must shrink, schedule **Compact database** for a quiet period. Keep DNS failover available. This rewrites the database, can delay management writes, and can strand log entries if buffers rotate. Faro checks for twice the allocated database plus the configured emergency reserve and another 64 MiB locally, and space for a temporary copy. A busy checkpoint can defer the operation. See [SQLite VACUUM](https://sqlite.org/lang_vacuum.html).
7. Check free space on the host and in Faro, test a lookup from a client and confirm Activity records new traffic. Inspect local records, protections and the time of the next cleanup.

## Recommended settings

| Setting | Initial value | Effect |
| --- | --- | --- |
| DNS history and system events | 7 days each | Existing installations retain their saved age for both until separately configured. Choose 1–3,650 days. |
| Migration backups | 2 files, 90 days, 8,192 MiB | Newest first, subject to all limits. The latest recovery point survives even when oversized. Age or size zero disables that limit. |
| Database budget | 0 MiB, disabled | Optional soft cap on used SQLite pages across all tables. Hitting it pauses best-effort history writes. It never authorizes early deletion. |
| Warning / critical / emergency | 80 / 90 / 95% used | Also triggered by 4× / 2× / 1× the emergency reserve (256 MiB by default). |
| Scheduled maintenance | At start and every six hours | Extra passes for a backlog, with a cooldown for pressure and failures. No scheduled full VACUUM. |

Change policy under **Automatic retention → Review changes**. The preview estimates currently eligible rows and backup files. Saving can cause later automatic deletion. Leaving the default backup budget enabled can result in just one large snapshot being retained. Raise the budget before an upgrade if several large recovery points must be kept. Keep independent encrypted copies off the host.

### How to read the numbers

- **Faro files** sums file lengths in managed locations, including the database, sidecars, recognized recovery files, generated DNS files, log buffer, icons and migration archives. Capacity and free space refer to the live database filesystem. Docker engine logs, image layers, filesystem overhead, NAS snapshots and unrelated files are outside this estimate.
- **Reusable SQLite pages** are the freelist multiplied by page size. They are already part of database allocation. Partial pages and fragmentation can change the result of compaction. File shrinkage compares the main file and WAL before and after the operation. Concurrent activity can affect the comparison. Deleted backup file sizes are reported separately.
- The growth estimate uses the change in used SQLite pages over at least one hour of continuous uptime, with a new baseline after 24 hours. Days to full uses available filesystem space and positive growth. It assumes steady demand. It cannot predict imports, backup creation, log bursts or other applications. A restart restarts sampling.
- A sustained checkpoint backlog suggests a reader, backup or writer holding a snapshot. Let long queries finish. Check simultaneous exports and external SQLite readers. Faro does not kill readers or manually truncate live files.
- Critical pressure triggers cleanup of eligible data. In emergency mode, history pauses while existing DNS configuration remains available. The monitor checks every minute. Free more than the threshold with a margin of one percentage point and 25% above the free-space reserve. A database budget pause resumes below budget. A WAL pause requires checkpoint progress. Configuration writes still need disk space.
- While paused, requests may fall out of the rotating logs permanently. Check the last pause and new activity after recovery. Cache and raw log files have independent limits. See [deployment settings](configuration.md#log-and-data-options).

## Optional separate backup volume

Keep live SQLite and its sidecars together on a local filesystem. The default named volume and `/config/migrations` need no extra mount. Use a dedicated directory per Faro instance. For a custom path, mount and verify the destination first, then create a regular file named `.faro-backups` **on that storage**. Do this once, never in a startup script. Existing custom destinations also need this marker before upgrading. Verify permissions and the filesystem identity with `findmnt -T /mnt/appdata/faro/migrations` on Linux. If mounting over the default location, set `FARO_REQUIRE_BACKUP_MOUNT=1` too.

The [optional Compose override](../docker-compose.migrations.yml) uses an already provisioned directory on the Docker host. Validate the merge with `docker compose -f docker-compose.yml -f docker-compose.migrations.yml config --quiet` and use the same pair of files for upgrades and restarts.

```yaml
services:
  faro:
    environment:
      FARO_MIGRATION_BACKUP_DIR: /migration-archive
      FARO_REQUIRE_BACKUP_MOUNT: "1"
    volumes:
      - type: bind
        source: /mnt/appdata/faro/migrations
        target: /migration-archive
        bind:
          create_host_path: false
```

Merge this with the existing Compose file and verify the resolved configuration still mounts `faro-config:/config`. A missing marker or destination blocks creation of a required upgrade snapshot. Fix the mount and retry. Faro does not fall back to local backup storage. A missing archive at runtime is reported separately while eligible history can still be pruned. A hung network filesystem can delay maintenance. Keep previous locations available for interrupted recovery. Moving files does not rewrite recorded paths, so older files may become protected as unverified.

## Upgrade and rollback

- API clients using `POST /api/maintenance` must send `confirm: true` for changes. A preview needs no confirmation. A legacy one-time prune still accepts `retention_days` and optional `compact`, which defaults to false. Refresh any open browser tabs after the update.
- Before upgrading, take a complete offline copy. Archive cleanup can run on first startup. Pin the prior image tag and keep the original Compose configuration. Follow [Update Faro](updates.md) with the image containing these changes. The storage release keeps schema version 16 and requires no new full snapshot solely to enable these controls.
- Older database versions still use normal migration backups. Plan for the snapshot and a staged recovery copy, plus working headroom. A missing destination, failed integrity check or insufficient space must be resolved before retrying. Never edit upgrade status to bypass recovery.
- If rollback is necessary, stop Faro, preserve the current volume and all sidecars, and restore the verified pre-upgrade copy to a separate empty local volume with matching backup mounts. Start the matching prior image against that volume. Verify DNS, login, data, integrations and activity before directing users back. An older release may apply a single retention age and may omit some newer decision details. Rolling back the image alone cannot restore deleted history or backups.
