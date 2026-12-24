package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"
)

var snapshotPattern = regexp.MustCompile(`^faro-pre-migration-([0-9]{8}T[0-9]{6}\.[0-9]{9}Z)-from-([0-9]+)-to-([0-9]+)\.db$`)

type MigrationBackup struct {
	Name      string    `json:"name"`
	Bytes     int64     `json:"bytes"`
	Created   time.Time `json:"created"`
	Protected string    `json:"protected,omitempty"`
	Eligible  bool      `json:"eligible"`
	info      os.FileInfo
}

func (s *Store) BackupDirectory() (string, error) {
	local := filepath.Join(s.Directory(), migrationBackupDir)
	dir := os.Getenv("FARO_MIGRATION_BACKUP_DIR")
	if dir == "" {
		dir = local
	}
	dir = filepath.Clean(dir)
	if dir == local && os.Getenv("FARO_REQUIRE_BACKUP_MOUNT") != "1" {
		if err := os.MkdirAll(dir, 0750); err != nil {
			return dir, err
		}
	} else {
		// Never create a mountpoint or a marker on a fallback filesystem.
		marker, err := os.Lstat(filepath.Join(dir, ".faro-backups"))
		if err != nil || !marker.Mode().IsRegular() {
			return dir, errors.New("backup destination unavailable: check the mount and its .faro-backups marker")
		}
	}
	st, err := os.Lstat(dir)
	if err != nil {
		return dir, err
	}
	if !st.IsDir() || st.Mode()&0222 == 0 {
		return dir, errors.New("backup destination is not a writable directory")
	}
	return dir, nil
}

// A filename isn't proof of a successful migration. Follow the previous
// completed upgrade recorded in each snapshot, including pre-feature files.
// Read only the metadata page(s), without creating WAL/SHM on the archive.
func previousBackup(ctx context.Context, path string) (string, bool) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", false
	}
	name := filepath.ToSlash(abs)
	if name[0] != '/' {
		name = "/" + name
	}
	u := url.URL{Scheme: "file", Path: name}
	db, err := sql.Open("sqlite3", u.String()+"?mode=ro&immutable=1")
	if err != nil {
		return "", false
	}
	defer db.Close()
	var version int
	match := snapshotPattern.FindStringSubmatch(filepath.Base(path))
	if match == nil || db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version) != nil || strconv.Itoa(version) != match[2] {
		return "", false
	}
	var previous string
	if db.QueryRowContext(ctx, "SELECT backup_path FROM faro_upgrade_state WHERE id=1 AND status='complete'").Scan(&previous) != nil {
		return "", version == 0
	}
	return previous, true
}

func (s *Store) MigrationBackups(ctx context.Context, p StoragePolicy) ([]MigrationBackup, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	return s.backups(ctx, p)
}
func (s *Store) backups(ctx context.Context, p StoragePolicy) ([]MigrationBackup, error) {
	dir, err := s.BackupDirectory()
	if err != nil {
		return nil, err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	list := []MigrationBackup{}
	for _, file := range files {
		match := snapshotPattern.FindStringSubmatch(file.Name())
		if match == nil || file.Type()&os.ModeSymlink != 0 {
			continue
		}
		date, err := time.Parse("20060102T150405.000000000Z", match[1])
		if err != nil {
			continue
		}
		st, err := file.Info()
		if err != nil {
			return nil, err
		}
		if !st.Mode().IsRegular() {
			continue
		}
		list = append(list, MigrationBackup{Name: file.Name(), Created: date, Bytes: st.Size(), info: st, Protected: "Unverified or recovery file"})
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Created.After(list[j].Created) })
	state, err := ReadUpgradeState(s.Path)
	if err != nil {
		return list, err
	}
	if state.Status != "complete" {
		return list, nil
	}
	var path string
	if err := s.DB.QueryRowContext(ctx, "SELECT backup_path FROM faro_upgrade_state WHERE id=1 AND status='complete'").Scan(&path); err != nil {
		return list, err
	}
	if path != state.BackupPath || path == "" {
		return list, nil
	}
	var total int64
	count := 0
	for i := range list {
		b := &list[i]
		if filepath.Join(dir, b.Name) != filepath.Clean(path) {
			continue
		}
		previous, valid := previousBackup(ctx, path)
		if !valid {
			break
		}
		count++
		total += b.Bytes
		if count == 1 {
			b.Protected = "Latest recovery point"
		} else {
			b.Protected = ""
			b.Eligible = count > p.BackupCount || (p.BackupMiB > 0 && total > p.BackupMiB*MiB) || (p.BackupDays > 0 && time.Since(b.Created) > time.Duration(p.BackupDays)*24*time.Hour)
		}
		path = previous
	}
	return list, ctx.Err()
}

// Remove oldest first. Unlinked files and failed migrations are deliberately
// left for operator review, even if this exceeds the requested budget.
func (s *Store) CleanupBackups(ctx context.Context, p StoragePolicy, name string) (int64, error) {
	s.backupMu.Lock()
	defer s.backupMu.Unlock()
	if err := p.Validate(); err != nil {
		return 0, err
	}
	list, err := s.backups(ctx, p)
	if err != nil {
		return 0, err
	}
	var removed int64
	for i := len(list) - 1; i >= 0; i-- {
		b := list[i]
		if b.Protected != "" || (name == "" && !b.Eligible) || (name != "" && b.Name != name) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return removed, err
		}
		dir, err := s.BackupDirectory()
		if err != nil {
			return removed, err
		}
		path := filepath.Join(dir, b.Name)
		st, err := os.Lstat(path)
		if err != nil || !os.SameFile(st, b.info) || st.Size() != b.Bytes || !st.ModTime().Equal(b.info.ModTime()) {
			return removed, fmt.Errorf("backup changed, refresh before removing %s", b.Name)
		}
		if err := os.Remove(path); err != nil {
			return removed, err
		}
		removed += b.Bytes
		if name != "" {
			return removed, nil
		}
	}
	if name != "" {
		return 0, errors.New("backup is protected or unavailable")
	}
	return removed, nil
}
