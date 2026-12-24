package querylog

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/derek/faro/internal/db"
	"github.com/derek/faro/internal/retention"
)

func TestConcurrentHistoryAndEmergencyPause(t *testing.T) {
	s, err := db.Open(filepath.Join(t.TempDir(), "faro.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err := s.DB.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<4096)
 INSERT INTO dns_queries(timestamp,client_ip,domain,query_type,action,source)
 SELECT datetime('now','-10 days'),'192.0.2.10','old.example','A','allowed','cache' FROM n`); err != nil {
		t.Fatal(err)
	}
	tail := NewTailer(s, "test")
	batch := []logEntry{{domain: "new.example", clientIP: "192.0.2.23", queryType: "A", observed: true, upstream: "1.1.1.1", rcode: "NOERROR"}}
	s.UpdateMonitor(func(v *db.Monitor) { v.Paused = "Low filesystem space" })
	if err := tail.insertBatch(ctx, batch); err != errStoragePaused {
		t.Fatal(err)
	}
	s.UpdateMonitor(func(v *db.Monitor) { v.Paused = "" })
	done := make(chan error, 1)
	go func() { _, e := retention.SafeCleanup(ctx, s, true); done <- e }()
	for i := 0; i < 24; i++ {
		if err := tail.insertBatch(ctx, batch); err != nil {
			t.Fatal(err)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.DB.QueryRow("SELECT count(*) FROM dns_queries").Scan(&n); err != nil || n != 24 {
		t.Fatal(err, n)
	}
}
