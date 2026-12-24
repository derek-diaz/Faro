import test from "node:test";
import assert from "node:assert/strict";
import { bytes, forecast, cleanupMessage } from "../src/utils/storage.ts";

test("storage uses binary units and distinguishes missing forecasts from urgent ones", () => {
  assert.equal(bytes(13 * 1024 ** 3), "13 GiB");
  assert.equal(bytes(-1024), "-1 KiB");
  assert.equal(forecast(null), "No growth estimate");
  assert.equal(forecast(0.25), "Less than one day");
  assert.equal(forecast(12.32), "12.3 days");
});

test("cleanup does not report reusable pages as recovered disk space", () => {
  const result = cleanupMessage({ queries_deleted: 50, events_deleted: 3, backups_removed: 1024, reclaimed_bytes: 0, reusable: 2 ** 20 });
  assert.match(result, /Backup files removed — 1 KiB/);
  assert.match(result, /Measured database and WAL decrease — 0 B/);
  assert.match(result, /SQLite can reuse 1 MiB/);
});
