export function bytes(n: number) {
  const unit = Math.min(4, Math.max(0, Math.floor(Math.log2(Math.abs(n) || 1) / 10)));
  return (n / 1024 ** unit).toLocaleString(undefined, { maximumFractionDigits: 2 }) + " " + ["B", "KiB", "MiB", "GiB", "TiB"][unit];
}

export function forecast(days: number | null) {
  if (days == null || !Number.isFinite(days) || days < 0) return "No growth estimate";
  return days < 1 ? "Less than one day" : days.toFixed(1) + " days";
}

// Distinguish measured file shrinkage from pages which remain in SQLite.
export function cleanupMessage(r: {
  queries_deleted: number; events_deleted: number; backups_removed: number; reclaimed_bytes: number; reusable: number;
}) {
  return "Removed " + r.queries_deleted.toLocaleString() + " requests and " + r.events_deleted.toLocaleString() +
    " events. Backup files removed — " + bytes(r.backups_removed) + ". Measured database and WAL decrease — " + bytes(r.reclaimed_bytes) +
    ". SQLite can reuse " + bytes(r.reusable) + ".";
}
