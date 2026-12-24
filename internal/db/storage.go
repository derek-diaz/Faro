package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

const MiB int64 = 1 << 20

type Space struct {
	Total int64 `json:"total"`
	Free  int64 `json:"free"`
}

func (v Space) Require(needed int64) error {
	if v.Total <= 0 || v.Free < needed {
		return fmt.Errorf("insufficient space: need %d MiB free including reserve, have %d MiB", (needed+MiB-1)/MiB, v.Free/MiB)
	}
	return nil
}
func RequireSpace(dir string, needed int64) error {
	v, err := DiskSpace(dir)
	if err != nil {
		return err
	}
	return v.Require(needed + 64*MiB)
}
func (s *Store) DatabaseSize(ctx context.Context) (int64, error) {
	var bytes int64
	err := s.DB.QueryRowContext(ctx, "SELECT page_count * page_size FROM pragma_page_count(),pragma_page_size()").Scan(&bytes)
	return bytes, err
}
func FileSize(path string) int64 {
	if st, err := os.Stat(path); err == nil {
		return st.Size()
	}
	return 0
}

type StoragePolicy struct {
	Queries     int   `json:"queries"`
	Events      int   `json:"events"`
	BackupCount int   `json:"backup_count"`
	BackupDays  int   `json:"backup_days"`
	BackupMiB   int64 `json:"backup_mib"`
	DatabaseMiB int64 `json:"database_mib"`
	Warning     int   `json:"warning"`
	Critical    int   `json:"critical"`
	Emergency   int   `json:"emergency"`
	ReserveMiB  int64 `json:"reserve_mib"`
}

func DefaultStoragePolicy() StoragePolicy {
	return StoragePolicy{Queries: 7, Events: 7, BackupCount: 2, BackupDays: 90, BackupMiB: 8192, Warning: 80, Critical: 90, Emergency: 95, ReserveMiB: 256}
}
func (p StoragePolicy) Validate() error {
	if p.Queries < 1 || p.Queries > 3650 || p.Events < 1 || p.Events > 3650 {
		return errors.New("history retention must be 1 to 3650 days")
	}
	if p.BackupCount < 1 || p.BackupCount > 100 || p.BackupDays < 0 || p.BackupDays > 3650 || p.BackupMiB < 0 || p.BackupMiB > 1<<30 || p.DatabaseMiB < 0 || p.DatabaseMiB > 1<<30 || p.ReserveMiB < 16 || p.ReserveMiB > 1<<30 {
		return errors.New("invalid storage policy: keep 1–100 backups, age 0–3650 days, nonnegative budgets and at least 16 MiB in reserve")
	}
	if p.Warning < 1 || p.Warning >= p.Critical || p.Critical >= p.Emergency || p.Emergency > 99 {
		return errors.New("warning, critical and emergency percentages must increase from 1 to 99")
	}
	return nil
}

// The existing retention_days setting stays authoritative, including for older clients.
func (s *Store) StoragePolicy(ctx context.Context) (StoragePolicy, error) {
	p := DefaultStoragePolicy()
	var days string
	var raw sql.NullString
	err := s.DB.QueryRowContext(ctx, "SELECT value,(SELECT value FROM settings WHERE key='storage_policy') FROM settings WHERE key='retention_days'").Scan(&days, &raw)
	if err != nil {
		return p, err
	}
	if raw.Valid {
		if e := json.Unmarshal([]byte(raw.String), &p); e != nil {
			return p, e
		}
	}
	p.Queries, err = strconv.Atoi(days)
	if err != nil {
		return p, err
	}
	if !raw.Valid {
		p.Events = p.Queries
	}
	return p, p.Validate()
}
func (s *Store) SaveStoragePolicy(ctx context.Context, p StoragePolicy) error {
	if err := p.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES('retention_days',?),('storage_policy',?)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=CURRENT_TIMESTAMP`, strconv.Itoa(p.Queries), string(raw))
	return err
}

type Monitor struct {
	Level      string   `json:"level"`
	Paused     string   `json:"paused,omitempty"`
	LastRun    string   `json:"last_run,omitempty"`
	NextRun    string   `json:"next_run,omitempty"`
	Error      string   `json:"error,omitempty"`
	Frames     int      `json:"frames"`
	Pending    int      `json:"pending"`
	Stalled    bool     `json:"stalled"`
	DailyBytes *int64   `json:"daily_bytes"`
	DaysLeft   *float64 `json:"days_left"`
	LastPause  string   `json:"last_pause,omitempty"`
}

func (s *Store) Monitor() Monitor {
	s.activityMu.RLock()
	defer s.activityMu.RUnlock()
	return s.monitor
}
func (s *Store) UpdateMonitor(change func(*Monitor)) {
	s.activityMu.Lock()
	defer s.activityMu.Unlock()
	change(&s.monitor)
}
func (s *Store) Checkpoint(ctx context.Context, truncate bool) (int, int, error) {
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer conn.Close()
	mode := "PASSIVE"
	if truncate {
		if _, err := conn.ExecContext(ctx, "PRAGMA busy_timeout=0"); err != nil {
			return 0, 0, err
		}
		defer conn.ExecContext(context.Background(), "PRAGMA busy_timeout=5000")
		mode = "TRUNCATE"
	}
	var busy, frames, done int
	err = conn.QueryRowContext(ctx, "PRAGMA wal_checkpoint("+mode+")").Scan(&busy, &frames, &done)
	if err == nil && busy != 0 {
		return frames, frames - done, errors.New("checkpoint busy")
	}
	return frames, frames - done, err
}
func (s *Store) Directory() string { return filepath.Dir(s.Path) }
func NowString() string            { return time.Now().UTC().Format(time.RFC3339) }
