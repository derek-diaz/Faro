package retention

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/derek/faro/internal/db"
)

func storageFixture(t *testing.T) *db.Store {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("FARO_MIGRATION_BACKUP_DIR", "")
	t.Setenv("FARO_FAVICON_DIR", filepath.Join(dir, "favicons"))
	t.Setenv("FARO_COREDNS_LOG_PATH", filepath.Join(dir, "logs", "query.log"))
	s, err := db.Open(filepath.Join(dir, "faro.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestStoragePressureAndForecast(t *testing.T) {
	s := storageFixture(t)
	m := NewManager(s)
	p := db.DefaultStoragePolicy()
	now := time.Now()
	for i, test := range []struct {
		pct    int
		level  string
		paused bool
	}{{80, "warning", false}, {90, "critical", false}, {95, "emergency", true}, {94, "critical", false}, {50, "normal", false}} {
		m.observe(now.Add(time.Duration(i)*time.Hour), p, db.Space{Total: 100 << 30, Free: int64(100-test.pct) << 30}, int64(1+i)<<20, 0, 0, 0, nil)
		s.ReportActivityWriteSuccess()
		if v := s.Monitor(); v.Level != test.level || s.ActivityStorageWriteAllowed() == test.paused {
			t.Fatalf("pressure %d %+v", test.pct, v)
		}
	}
	v := s.Monitor()
	if v.DailyBytes == nil || *v.DailyBytes != 24*db.MiB || v.DaysLeft == nil || v.LastPause == "" {
		t.Fatal(v)
	}
	p.DatabaseMiB = 1
	m.observe(now, p, db.Space{Total: 100 << 30, Free: 99 << 30}, db.MiB, 0, 0, 0, nil)
	if s.ActivityStorageWriteAllowed() {
		t.Fatal("budget did not pause writes")
	}
	m.observe(now, p, db.Space{Total: 100 << 30, Free: 99 << 30}, db.MiB-1, 0, 0, 0, nil)
	if !s.ActivityStorageWriteAllowed() {
		t.Fatal("budget recovery failed")
	}
	m.observe(now, p, db.Space{Total: 1024 << 20, Free: 200 << 20}, 0, 0, 0, 0, nil)
	if s.ActivityStorageWriteAllowed() {
		t.Fatal("absolute reserve ignored")
	}
}

func TestPinnedReaderAndCheckpointRecovery(t *testing.T) {
	s := storageFixture(t)
	ctx := context.Background()
	if _, _, err := s.Checkpoint(ctx, true); err != nil {
		t.Fatal(err)
	}
	conn, err := s.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, "BEGIN DEFERRED"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := conn.QueryRowContext(ctx, "SELECT count(*) FROM events").Scan(&n); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 20; i++ {
		if _, err := s.DB.Exec("INSERT INTO events(timestamp,type,title) VALUES(CURRENT_TIMESTAMP,'test','test')"); err != nil {
			t.Fatal(err)
		}
	}
	frames, pending, err := s.Checkpoint(ctx, false)
	if err != nil || pending <= 0 {
		t.Fatal(frames, pending, err)
	}
	m := NewManager(s)
	now := time.Now()
	p := db.DefaultStoragePolicy()
	space := db.Space{Total: 100 << 30, Free: 70 << 30}
	m.observe(now, p, space, 0, 0, frames, pending, err)
	m.observe(now.Add(time.Minute), p, space, 0, 130*db.MiB, frames, pending, err)
	if !s.Monitor().Stalled || s.ActivityStorageWriteAllowed() {
		t.Fatal("did not detect persistent backlog")
	}
	if _, _, e := s.Checkpoint(ctx, true); e == nil {
		t.Fatal("reader was not protected")
	}
	if _, err := conn.ExecContext(ctx, "ROLLBACK"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Checkpoint(ctx, true); err != nil || db.FileSize(s.Path+"-wal") != 0 {
		t.Fatal("truncate failed", err)
	}
	m.observe(now.Add(2*time.Minute), p, space, 0, 0, 0, 0, nil)
	if s.Monitor().Stalled || !s.ActivityStorageWriteAllowed() {
		t.Fatal("ingestion stayed paused")
	}
}

func TestSeparatePoliciesAndMaintenanceInventory(t *testing.T) {
	s := storageFixture(t)
	ctx := context.Background()
	p := db.DefaultStoragePolicy()
	p.Events = 30
	if err := s.SaveStoragePolicy(ctx, p); err != nil {
		t.Fatal(err)
	}
	_, err := s.DB.Exec(`
 INSERT INTO dns_queries(timestamp,client_ip,domain,query_type,action,source) VALUES(datetime('now','-10 days'),'192.0.2.1','test.example','A','allowed','cache');
 INSERT INTO events(timestamp,type,title) VALUES(datetime('now','-10 days'),'a','keep'),(datetime('now','-31 days'),'b','delete');
 INSERT INTO domain_favicons(domain,updated_at) VALUES('expired.example',datetime('now','-2 days')),('new.example',CURRENT_TIMESTAMP);
 INSERT INTO users(username,password_hash) VALUES('maintenance','test');
 INSERT INTO auth_sessions(user_id,token_hash,expires_at) SELECT id,'expired',datetime('now','-1 day') FROM users WHERE username='maintenance';
 INSERT INTO notification_states(user_id,event_key,updated_at) SELECT id,'expired',datetime('now','-31 days') FROM users WHERE username='maintenance';
 INSERT INTO notification_states(user_id,event_key,updated_at) SELECT id,'*',datetime('now','-31 days') FROM users WHERE username='maintenance';
 INSERT INTO devices(id,name) VALUES(1,'device');
 INSERT INTO troubleshooting_exceptions(token,client_ip,device_id,protection_id,domain,expires_at) SELECT 'a','192.0.2.1',1,id,'test.example',datetime('now','-2 days') FROM protection_profiles WHERE is_default=1;
 `)
	if err != nil {
		t.Fatal(err)
	}
	counts, err := Preview(ctx, s, p)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range expiries(p, time.Now()) {
		if counts[e.table] != 1 {
			t.Fatalf("%s: %v", e.table, counts)
		}
	}
	dir := filepath.Join(s.Directory(), "logs")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "query.log"), []byte("abc"), 0600); err != nil {
		t.Fatal(err)
	}
	r, err := SafeCleanup(ctx, s, true)
	if err != nil || r.EventsDeleted != 1 || r.QueriesDeleted != 1 {
		t.Fatal(r, err)
	}
	stats, err := Snapshot(ctx, s)
	if err != nil || stats.EventCount != 1 || stats.QueryCount != 0 || stats.Logs != 3 || stats.Total < stats.DBFile+stats.WAL+stats.BackupBytes+3 {
		t.Fatal(stats, err)
	}
	for table, want := range map[string]int{"notification_states": 1, "auth_sessions": 0, "users": 1, "domain_favicons": 1, "troubleshooting_exceptions": 0, "devices": 1} {
		var n int
		if e := s.DB.QueryRow("SELECT count(*) FROM " + table).Scan(&n); e != nil || n != want {
			t.Fatal(table, n, e)
		}
	}
	if _, err := s.DB.Exec("UPDATE settings SET value='oops' WHERE key='retention_days'"); err != nil {
		t.Fatal(err)
	}
	if _, err := SafeCleanup(ctx, s, true); err == nil {
		t.Fatal("invalid setting used for deletion")
	}
}

func TestLegacyIndexCleanupAndCompactionSpace(t *testing.T) {
	s := storageFixture(t)
	ctx := context.Background()
	if _, err := s.DB.Exec("CREATE INDEX idx_dns_queries_action ON dns_queries(action)"); err != nil {
		t.Fatal(err)
	}
	if _, err := Optimize(ctx, s, false); err != nil {
		t.Fatal(err)
	}
	st, err := Snapshot(ctx, s)
	if err != nil || st.Redundant != 0 {
		t.Fatal(err, st.Redundant)
	}
	p := st.Policy
	p.ReserveMiB = 1 << 30
	if err := s.SaveStoragePolicy(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := Optimize(ctx, s, true); err == nil {
		t.Fatal("insufficient headroom ignored")
	}
}

func TestSchedulerRunsAndStops(t *testing.T) {
	s := storageFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	m := NewManager(s)
	m.Interval = 100 * time.Millisecond
	done := make(chan struct{})
	go func() { defer close(done); m.Run(ctx) }()
	defer func() { cancel(); <-done }()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		v := s.Monitor()
		if v.NextRun != "" && v.LastRun != "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(s.Monitor())
}
