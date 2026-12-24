package retention

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/derek/faro/internal/db"
)

var ErrBusy = errors.New("maintenance is running; try again later")

// Keep the original manual age override for API clients. Scheduled jobs
// always use the persisted, independently validated query and event cutoffs.
func Prune(ctx context.Context, s *db.Store, days int, compact bool) (Result, error) {
	p, err := s.StoragePolicy(ctx)
	if err != nil {
		return Result{}, err
	}
	p.Queries = days
	p.Events = days
	return cleanup(ctx, s, p, compact, false, false)
}

func CleanupPolicy(ctx context.Context, s *db.Store, p db.StoragePolicy) (Result, error) {
	return cleanup(ctx, s, p, false, true, false)
}

func SafeCleanup(ctx context.Context, s *db.Store, scheduled bool) (Result, error) {
	p, err := s.StoragePolicy(ctx)
	if err != nil {
		return Result{}, err
	}
	return cleanup(ctx, s, p, false, true, scheduled)
}

type expiry struct {
	table, key, field string
	cutoff            time.Time
}

func expiries(p db.StoragePolicy, now time.Time) []expiry {
	events := now.AddDate(0, 0, -p.Events)
	return []expiry{
		{"dns_queries", "id", "timestamp", now.AddDate(0, 0, -p.Queries)},
		{"events", "id", "timestamp", events},
		{"notification_states", "rowid", "updated_at", events},
		{"auth_sessions", "rowid", "expires_at", now},
		{"troubleshooting_exceptions", "rowid", "expires_at", now.Add(-24 * time.Hour)},
		{"domain_favicons", "id", "updated_at", now.Add(-24 * time.Hour)},
	}
}
func (e expiry) where() string {
	cond := "datetime(" + e.field + ") < datetime(?)"
	switch e.table {
	case "notification_states":
		cond += " AND event_key <> '*'"
	case "domain_favicons":
		cond += " AND local_path=''"
	}
	return cond
}
func Preview(ctx context.Context, s *db.Store, p db.StoragePolicy) (map[string]int64, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	counts := map[string]int64{}
	for _, e := range expiries(p, time.Now().UTC()) {
		var n int64
		if err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM "+e.table+" WHERE "+e.where(), e.cutoff.Format(time.RFC3339)).Scan(&n); err != nil {
			return nil, err
		}
		counts[e.table] = n
	}
	return counts, nil
}

func fileBytes(s *db.Store) int64 { return db.FileSize(s.Path) + db.FileSize(s.Path+"-wal") }

func cleanup(ctx context.Context, s *db.Store, p db.StoragePolicy, compact, safe, scheduled bool) (Result, error) {
	var r Result
	if err := p.Validate(); err != nil {
		return r, err
	}
	if !s.Maintenance.TryLock() {
		return r, ErrBusy
	}
	defer s.Maintenance.Unlock()
	if safe {
		var err error
		expected := p
		p, err = s.StoragePolicy(ctx)
		if err != nil {
			return r, err
		}
		if p != expected {
			return r, errors.New("policy changed; review the new limits")
		}
	}
	r.RetentionDays = p.Queries
	// Deletions use a single cutoff per invocation.
	jobs := expiries(p, time.Now().UTC())
	r.Cutoff = jobs[0].cutoff.Format(time.RFC3339)
	var backupErr error
	if safe {
		r.BackupsRemoved, backupErr = s.CleanupBackups(ctx, p, "")
	}
	r.BeforeBytes = fileBytes(s)
	if compact {
		if err := compactionSpace(ctx, s, p); err != nil {
			return r, err
		}
	}
	// Work in short independent transactions, sharing the writer with ingestion.
	for _, job := range jobs {
		if !safe && job.table == "auth_sessions" {
			break
		}
		query := fmt.Sprintf("DELETE FROM %[1]s WHERE %[2]s IN (SELECT %[2]s FROM %[1]s WHERE %[3]s LIMIT ?)", job.table, job.key, job.where())
		for batch := 0; ; batch++ {
			if batch%8 == 0 {
				if err := db.RequireSpace(s.Directory(), 0); err != nil {
					return r, err
				}
				if err := checkpointGuard(ctx, s); err != nil {
					return r, err
				}
			}
			res, err := s.DB.ExecContext(ctx, query, job.cutoff.Format(time.RFC3339), pruneBatchSize)
			if err != nil {
				return r, fmt.Errorf("pruning %s: %w", job.table, err)
			}
			n, err := res.RowsAffected()
			if err != nil {
				return r, err
			}
			switch job.table {
			case "dns_queries":
				r.QueriesDeleted += n
			case "events":
				r.EventsDeleted += n
			}
			if n < pruneBatchSize {
				break
			}
			if scheduled && batch >= 63 {
				r.Partial = true
				break
			}
			select {
			case <-ctx.Done():
				return r, ctx.Err()
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	if safe {
		if err := trimIcons(ctx, s); err != nil {
			return r, err
		}
	}
	if compact {
		if err := compactDB(ctx, s, p); err != nil {
			return r, err
		}
		r.Compacted = true
	}
	r.CompletedAt = db.NowString()
	if err := storePruneResult(ctx, s.DB, r.CompletedAt, r.QueriesDeleted, r.EventsDeleted); err != nil {
		return r, err
	}
	if _, _, err := s.Checkpoint(ctx, false); err == nil && (compact || db.FileSize(s.Path+"-wal") > 32*db.MiB) {
		_, _, _ = s.Checkpoint(ctx, true)
	}
	r.AfterBytes = fileBytes(s)
	r.ReclaimedBytes = max(0, r.BeforeBytes-r.AfterBytes)
	r.Reusable, _ = reusable(ctx, s)
	return r, backupErr
}

func checkpointGuard(ctx context.Context, s *db.Store) error {
	if db.FileSize(s.Path+"-wal") < 32*db.MiB {
		return nil
	}
	_, pending, err := s.Checkpoint(ctx, false)
	if err != nil {
		return err
	}
	if pending == 0 {
		_, _, _ = s.Checkpoint(ctx, true)
	}
	if db.FileSize(s.Path+"-wal") >= 128*db.MiB {
		return errors.New("large WAL is still busy; let readers finish before resuming maintenance")
	}
	return nil
}
func reusable(ctx context.Context, s *db.Store) (int64, error) {
	var free int64
	err := s.DB.QueryRowContext(ctx, "SELECT freelist_count * page_size FROM pragma_freelist_count(),pragma_page_size()").Scan(&free)
	return free, err
}
func compactionSpace(ctx context.Context, s *db.Store, p db.StoragePolicy) error {
	size, err := s.DatabaseSize(ctx)
	if err != nil {
		return err
	}
	if err := db.RequireSpace(s.Directory(), 2*size+p.ReserveMiB*db.MiB); err != nil {
		return fmt.Errorf("cannot compact: %w", err)
	}
	tmp := os.Getenv("SQLITE_TMPDIR")
	if tmp == "" {
		tmp = os.TempDir()
	}
	return db.RequireSpace(tmp, size)
}
func compactDB(ctx context.Context, s *db.Store, p db.StoragePolicy) error {
	if err := compactionSpace(ctx, s, p); err != nil {
		return err
	}
	if _, _, err := s.Checkpoint(ctx, true); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "VACUUM")
	return err
}

// Drop only named prefix indexes which have a verified, longer replacement.
// Existing installations opt in, avoiding a large startup migration snapshot.
var prefixIndexes = map[string]string{"domain": "domain_timestamp", "action": "action_timestamp", "client_ip": "client_timestamp", "device_timestamp": "device_timestamp_id"}

func Optimize(ctx context.Context, s *db.Store, compact bool) (Result, error) {
	var r Result
	if !s.Maintenance.TryLock() {
		return r, ErrBusy
	}
	defer s.Maintenance.Unlock()
	p, err := s.StoragePolicy(ctx)
	if err != nil {
		return r, err
	}
	r.BeforeBytes = fileBytes(s)
	if compact {
		if err := compactDB(ctx, s, p); err != nil {
			return r, err
		}
		r.Compacted = true
	} else {
		size, err := s.DatabaseSize(ctx)
		if err != nil {
			return r, err
		}
		if err := db.RequireSpace(s.Directory(), size+p.ReserveMiB*db.MiB); err != nil {
			return r, err
		}
		for key, replacement := range prefixIndexes {
			if err := checkpointGuard(ctx, s); err != nil {
				return r, err
			}
			var ready bool
			if err := s.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM pragma_index_list('dns_queries') WHERE name=? AND partial=0)", "idx_dns_queries_"+replacement).Scan(&ready); err != nil {
				return r, err
			}
			if !ready {
				return r, errors.New("missing replacement index")
			}
			if _, err := s.DB.ExecContext(ctx, "DROP INDEX IF EXISTS idx_dns_queries_"+key); err != nil {
				return r, err
			}
		}
	}
	_, _, _ = s.Checkpoint(ctx, true)
	r.AfterBytes = fileBytes(s)
	r.ReclaimedBytes = max(0, r.BeforeBytes-r.AfterBytes)
	r.Reusable, err = reusable(ctx, s)
	r.CompletedAt = db.NowString()
	return r, err
}

// Keep a bounded cache. Only unlink regular icons derived from validated
// database domains in the configured cache, never arbitrary stored paths.
func trimIcons(ctx context.Context, s *db.Store) error {
	dir := iconDir(s)
	rows, err := s.DB.QueryContext(ctx, "SELECT id,domain,local_path FROM domain_favicons WHERE local_path<>'' ORDER BY id DESC")
	if err != nil {
		return err
	}
	defer rows.Close()
	var total int64
	var expired []int64
	for rows.Next() {
		var id int64
		var domain, path string
		if err := rows.Scan(&id, &domain, &path); err != nil {
			return err
		}
		clean, err := db.NormalizeDomain(domain)
		if err != nil || clean != domain || path != filepath.Join(dir, clean+".ico") {
			continue
		}
		st, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			expired = append(expired, id)
		} else if err == nil && st.Mode().IsRegular() {
			total += st.Size()
			if total > 64*db.MiB && os.Remove(path) == nil {
				expired = append(expired, id)
			}
		}
		if len(expired) >= 1024 {
			break
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, id := range expired {
		if _, err := s.DB.ExecContext(ctx, "DELETE FROM domain_favicons WHERE id=?", id); err != nil {
			return err
		}
	}
	return nil
}
