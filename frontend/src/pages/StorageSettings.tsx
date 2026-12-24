import { useState } from "react";
import { Database, HardDrive, Settings2 } from "lucide-react";
import { api, type Archive, type MaintenanceAction, type MaintenanceStorage, type StoragePolicy } from "../api/client";
import { Button } from "../components/ui/button";
import { Input } from "../components/ui/input";
import { ConfirmDialog } from "../components/ConfirmDialog";
import { bytes, forecast, cleanupMessage } from "../utils/storage";
import "./storage.css";

const labels = {
  policy: "Save storage policy", cleanup: "Clean up expired data", indexes: "Remove redundant indexes",
  compact: "Compact database", delete: "Delete backup", prune: "Prune history"
};
type Review = { action: MaintenanceAction; body: string; policy: StoragePolicy; backup?: string };

function date(raw?: string) {
  return raw ? new Date(raw).toLocaleString() : "Not recorded";
}

export function StorageSettings({ storage: s, loading, refresh }: {
  storage: MaintenanceStorage; loading: boolean; refresh: () => void;
}) {
  const [draft, setDraft] = useState<StoragePolicy>();
  const [age, setAge] = useState<number>();
  const [working, setWorking] = useState(false);
  const [review, setReview] = useState<Review>();
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const form = draft ?? s.policy;
  const days = age ?? s.policy.queries;
  const busy = loading || working;
  const { space, monitor: m } = s;
  const used = space.total - space.free;
  const list = s.backups ?? [];
  const metrics = [
    ["Faro files", bytes(s.total_bytes) + (s.incomplete ? " or more" : "")],
    ["Database file", bytes(s.file_bytes)],
    ["Write-ahead log (WAL)", bytes(s.wal_bytes)],
    ["Reusable SQLite pages", bytes(s.database_reclaimable_bytes)],
    ["Migration backups (" + list.length + ")", s.destination_error ? "Unavailable" : bytes(s.backup_bytes)],
    ["Query log buffer", bytes(s.log_bytes)],
    ["Icon cache", bytes(s.cache_bytes)],
    ["Used database growth / day", m.daily_bytes == null ? "Measuring for at least 1 hour" : bytes(m.daily_bytes)],
    ["Estimated time to full", forecast(m.days_left)],
    ["Oldest DNS query", date(s.oldest_query)],
    ["Last cleanup", date(m.last_run ?? s.last_pruned_at)],
    ["Next scheduled cleanup", m.next_run ? date(m.next_run) : "Waiting for scheduler"]
  ];

  async function prepare(action: MaintenanceAction, file?: Archive) {
    setMessage(""); setError(""); setWorking(true);
    const policy = action === "policy" ? form : action === "prune" ? { ...s.policy, queries: days, events: days } : s.policy;
    try {
      let body: string;
      if (file) {
        body = file.name + " will be permanently removed. Estimated file size " + bytes(file.bytes) + ".";
      } else if (action === "compact") {
        body = "This rewrites the database and can delay configuration and history writes. Current reusable pages total " +
          bytes(s.database_reclaimable_bytes) + ". Actual savings vary. Allow at least " + bytes(2 * s.database_bytes + (policy.reserve_mib + 64) * 1024 ** 2) + " free on the database volume and room for a temporary copy.";
      } else if (action === "indexes") {
        body = "Remove " + s.redundant_indexes + " redundant indexes. This can take time and delay writes. Freed pages stay available to SQLite. No history or rules will be removed.";
      } else {
        const { counts, eligible, archive_unavailable } = await api.previewStorage(policy);
        const count = (key: string) => (counts[key] ?? 0).toLocaleString();
        body = (action === "policy" ? "Future runs will use these limits. " : "This cleanup cannot be undone. ") +
          "Currently eligible for deletion — " + count("dns_queries") + " DNS requests older than " + policy.queries +
          " days, " + count("events") + " system events older than " + policy.events + " days and " + count("notification_states") +
          " old notification states. SQLite will reuse freed pages. ";
        if (action !== "prune") body += "Expired sessions, old test records and cached icons may also be cleared. " +
          (archive_unavailable ? "Backup storage is unavailable." : "Eligible backup files total about " + bytes(eligible) + ".");
      }
      setReview({ action, body, policy, backup: file?.name });
    } catch (e) { setError(e instanceof Error ? e.message : "Could not prepare a preview."); }
    finally { setWorking(false); }
  }

  async function confirm() {
    if (!review || working) return;
    setWorking(true);
    try {
      const { action, policy, backup } = review;
      const r = await api.maintain(action, policy, backup);
      if (action === "policy") {
        setDraft(undefined); setAge(undefined); setMessage("Storage policy saved. The monitor checks limits every minute.");
      } else if (action === "delete") setMessage("Deleted backup file of " + bytes(r.backups_removed) + ".");
      else setMessage(cleanupMessage(r));
    } catch (e) { setError(e instanceof Error ? e.message : "Maintenance failed."); }
    finally { setReview(undefined); setWorking(false); refresh(); }
  }

  function field(key: keyof StoragePolicy, label: string, min = 0, max = 1073741824) {
    return <label>{label}<Input type="number" inputMode="numeric" min={min} max={max} required value={Number.isNaN(form[key]) ? "" : form[key]}
      onChange={e => setDraft({ ...form, [key]: e.target.valueAsNumber })} /></label>;
  }

  return <div className="storage-settings">
    <section className="panel">
      <div className="maintenance-section-heading"><HardDrive size={19} /><div><h2>Storage</h2>
        <p>{space.total ? bytes(space.free) + " free of " + bytes(space.total) + " on the database volume" : "Filesystem capacity unavailable"}</p></div></div>
      {space.total > 0 && <meter aria-label="Filesystem usage" min={0} max={100} low={s.policy.warning} high={s.policy.critical} optimum={0} value={100 * used / space.total} />}
      {m.level && m.level !== "normal" && <strong role="status">Storage level — {m.level}</strong>}
      {m.last_pause && <p>History last paused {date(m.last_pause)}. Some requests may be missing.</p>}
      {m.stalled && <p role="alert">Checkpoint stalled with {m.pending} pending pages. Check for a long-running reader or backup.</p>}
      {m.error && <p role="status">Maintenance update — {m.error}</p>}
      {s.destination_error && <p role="alert">{s.destination_error}</p>}
      <dl>{metrics.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
      <p>Faro files include managed external backups. Reusable pages are inside the database. Forecasts assume current database growth continues and other disk use stays steady.</p>
    </section>
    <section className="panel">
      <div className="maintenance-section-heading"><Settings2 size={19} /><div><h2>Automatic retention</h2><p>Runs at startup and every six hours, with additional checks when storage is low.</p></div></div>
      <form onSubmit={e => { e.preventDefault(); void prepare("policy"); }}>
        <fieldset disabled={busy}>
          {field("queries", "DNS history (days)", 1, 3650)}
          {field("events", "System events (days)", 1, 3650)}
          {field("backup_count", "Backups to keep", 1, 100)}
          {field("backup_days", "Backup age (days)", 0, 3650)}
          {field("backup_mib", "Backup budget (MiB)")}
          {field("database_mib", "Database budget (MiB)")}
        </fieldset>
        <p>Zero disables a budget or the backup age limit. Database limits pause history writes when used pages reach the budget. The latest recovery backup stays protected.</p>
        <details><summary>Disk protection thresholds</summary>
          <fieldset disabled={busy}>
            {field("warning", "Warning (%)", 1, 99)}{field("critical", "Critical (%)", 1, 99)}
            {field("emergency", "Emergency (%)", 1, 99)}{field("reserve_mib", "Emergency reserve (MiB)", 16)}
          </fieldset>
          <p>Critical pressure triggers safe cleanup. Emergency pressure pauses history until space recovers. Rotating logs can lose requests during a pause.</p>
        </details>
        <Button type="submit" disabled={busy || !draft}>Review changes</Button>
      </form>
    </section>
    <section className="panel">
      <div className="maintenance-section-heading"><Database size={19} /><div><h2>Maintenance</h2><p>Preview cleanup using saved limits. Compaction is separate and can delay writes.</p></div></div>
      <div className="storage-buttons">
        <Button disabled={busy} onClick={() => void prepare("cleanup")}>Preview cleanup</Button>
        <Button variant="outline" disabled={busy} onClick={() => void prepare("compact")}>Compact database</Button>
        {s.redundant_indexes > 0 && <Button variant="outline" disabled={busy} onClick={() => void prepare("indexes")}>Review redundant indexes</Button>}
      </div>
      <details><summary>One-time history cleanup</summary>
        <p>This overrides both history ages for this cleanup only. Automatic retention stays unchanged.</p>
        <div className="storage-buttons"><label>Delete logs older than (days)<Input type="number" min={1} max={3650} value={Number.isNaN(days) ? "" : days} onChange={e => setAge(e.target.valueAsNumber)} /></label>
        <Button variant="outline" disabled={busy || !Number.isInteger(days) || days < 1 || days > 3650} onClick={() => void prepare("prune")}>Preview history cleanup</Button></div>
      </details>
      <details><summary>Migration backups ({list.length})</summary>
        {list.length === 0 && <p>No snapshots available for review.</p>}
        {list.map(b => <div className="storage-file" key={b.name}>
          <div><strong>{date(b.created)} · {bytes(b.bytes)}</strong><p>{b.name}</p></div>
          {b.protected ? <span>{b.protected}</span> : <div>{b.eligible && <span>Eligible for cleanup </span>}<Button variant="outline" disabled={busy} onClick={() => void prepare("delete", b)}>Delete backup</Button></div>}
        </div>)}
      </details>
    </section>
    {(working || message || error) && <div className="storage-feedback" role={error ? "alert" : "status"}>{working ? "Working…" : error || message}</div>}
    {review && <ConfirmDialog title={labels[review.action] + "?"} confirmLabel={labels[review.action]} body={review.body} busy={working} busyLabel="Working…" onConfirm={() => void confirm()} onCancel={() => setReview(undefined)} />}
  </div>;
}
