package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Recreate the ledger chain produced by multiple releases, without generating
// fake file lists. Each snapshot references the previous successful upgrade.
func archiveFixture(t *testing.T) (*Store, []string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("FARO_MIGRATION_BACKUP_DIR", "")
	s, err := Open(filepath.Join(dir, "faro.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	var names []string
	for i := 0; i < 3; i++ {
		path, err := s.createMigrationBackup(ctx, CurrentSchemaVersion)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.setUpgradeState(ctx, UpgradeState{Status: "complete", BackupPath: path}); err != nil {
			t.Fatal(err)
		}
		names = append(names, path)
	}
	return s, names
}
func TestBackupChainAndRecoveryProtection(t *testing.T) {
	s, names := archiveFixture(t)
	ctx := context.Background()
	dir := filepath.Dir(names[0])
	alien := filepath.Join(dir, "faro-pre-migration-20150101T120000.000000000Z-from-1-to-2.db")
	if err := os.WriteFile(alien, []byte("not a Faro archive"), 0600); err != nil {
		t.Fatal(err)
	}
	p := DefaultStoragePolicy()
	list, err := s.MigrationBackups(ctx, p)
	if err != nil || len(list) != 5 || list[0].Protected == "" || list[1].Eligible || !list[2].Eligible || list[4].Protected == "" {
		t.Fatalf("unexpected chain %+v: %v", list, err)
	}
	for _, name := range []string{filepath.Base(names[2]), filepath.Base(alien), "../faro.db"} {
		if _, err := s.CleanupBackups(ctx, p, name); err == nil {
			t.Fatal("unprotected", name)
		}
	}
	if n, err := s.CleanupBackups(ctx, p, ""); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(names[0]); !os.IsNotExist(err) {
		t.Fatal("oldest archive retained", err)
	}
	for _, path := range []string{alien, names[1], names[2]} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
	p.BackupCount = 1
	for _, status := range []string{"in_progress", "failed", "recovered"} {
		if err := writeUpgradeState(s.UpgradeStatePath, UpgradeState{Status: status, BackupPath: names[1]}); err != nil {
			t.Fatal(err)
		}
		if n, err := s.CleanupBackups(ctx, p, ""); err != nil || n != 0 {
			t.Fatal(status, n, err)
		}
	}
}
func TestArchiveBudgetAndIndividualRemoval(t *testing.T) {
	s, names := archiveFixture(t)
	p := DefaultStoragePolicy()
	p.BackupCount = 99
	p.BackupMiB = 1
	ctx := context.Background()
	list, err := s.MigrationBackups(ctx, p)
	if err != nil || !list[2].Eligible || list[0].Eligible {
		t.Fatal(err, list)
	}
	if n, err := s.CleanupBackups(ctx, p, filepath.Base(names[0])); err != nil || n == 0 {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(names[2]); err != nil {
		t.Fatal(err)
	}
}
func TestMigrationDestinationGuard(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "nas")
	t.Setenv("FARO_MIGRATION_BACKUP_DIR", archive)
	path := filepath.Join(dir, "faro.db")
	if s, err := Open(path); err == nil {
		s.Close()
		t.Fatal("accepted absent mount")
	}
	if _, err := os.Stat(archive); !os.IsNotExist(err) {
		t.Fatal("created fallback directory")
	}
	if err := os.Mkdir(archive, 0750); err != nil {
		t.Fatal(err)
	}
	if s, err := Open(path); err == nil {
		s.Close()
		t.Fatal("accepted unmarked mount")
	}
	if err := os.WriteFile(filepath.Join(archive, ".faro-backups"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := os.Chmod(archive, 0555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(archive, 0750)
	if _, err := s.createMigrationBackup(context.Background(), 1); err == nil {
		t.Fatal("accepted read-only directory")
	}
}
func TestRecoveryRetriesMissingArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "faro.db")
	state := UpgradeState{Status: "in_progress", BackupPath: path + ".missing"}
	if err := writeUpgradeState(upgradeStatePath(path), state); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if s, err := Open(path); err == nil {
			s.Close()
			t.Fatal("opened interrupted schema without backup")
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("created new database on recovery failure")
	}
}
func TestStoragePolicyUpgrade(t *testing.T) {
	s, _ := archiveFixture(t)
	path := s.Path
	if _, err := s.DB.Exec("UPDATE settings SET value='45' WHERE key='retention_days'"); err != nil {
		t.Fatal(err)
	}
	s.Close()
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	p, err := reopened.StoragePolicy(context.Background())
	if err != nil || p.Queries != 45 || p.Events != 45 {
		t.Fatal(err, p)
	}
	if (Space{Total: 100, Free: 10}).Require(11) == nil {
		t.Fatal("ignored insufficient space")
	}
}

func TestWALSettingsAcrossPool(t *testing.T) {
	s, _ := archiveFixture(t)
	ctx := context.Background()
	for i := 0; i < sqlitePoolSize; i++ {
		conn, err := s.DB.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		for pragma, want := range map[string]int{"wal_autocheckpoint": 1000, "journal_size_limit": 16 << 20, "foreign_keys": 1} {
			var got int
			if err := conn.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
				t.Fatalf("%s=%d want %d (%v)", pragma, got, want, err)
			}
		}
	}
}

func TestBackupMaxAgeAndChangedFile(t *testing.T) {
	s, names := archiveFixture(t)
	ctx := context.Background()
	dir := filepath.Dir(names[0])
	old := filepath.Join(dir, "faro-pre-migration-20010101T000000.000000000Z-from-16-to-16.db")
	if err := os.Rename(names[2], old); err != nil {
		t.Fatal(err)
	}
	if err := s.setUpgradeState(ctx, UpgradeState{Status: "complete", BackupPath: old}); err != nil {
		t.Fatal(err)
	}
	latest, err := s.createMigrationBackup(ctx, CurrentSchemaVersion)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.setUpgradeState(ctx, UpgradeState{Status: "complete", BackupPath: latest}); err != nil {
		t.Fatal(err)
	}
	p := DefaultStoragePolicy()
	p.BackupCount = 99
	p.BackupMiB = 0
	list, err := s.MigrationBackups(ctx, p)
	if err != nil || !list[len(list)-1].Eligible {
		t.Fatal(list, err)
	}
	if err := os.WriteFile(old, []byte("unrelated file"), 0600); err != nil {
		t.Fatal(err)
	}
	if n, err := s.CleanupBackups(ctx, p, ""); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Fatal(err)
	}
}
