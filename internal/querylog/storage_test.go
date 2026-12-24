package querylog

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/derek/faro/internal/db"
	"github.com/derek/faro/internal/retention"
)

// Run explicitly so the regular suite doesn't write hundreds of MB to flash.
func TestStorageWorkload(t *testing.T) {
	if os.Getenv("FARO_STORAGE_BENCH") != "1" {
		t.Skip("set FARO_STORAGE_BENCH=1")
	}
	dir := t.TempDir()
	t.Setenv("FARO_MIGRATION_BACKUP_DIR", filepath.Join(dir, "migrations"))
	t.Setenv("FARO_UPGRADE_STATE_PATH", filepath.Join(dir, "faro-upgrade.json"))
	s, err := db.Open(filepath.Join(dir, "faro.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	tail := NewTailer(s, "test")
	const n = 102400
	start := time.Now().UTC().Truncate(time.Second).Add(-14 * 24 * time.Hour)
	size := func(suffix string) int64 {
		info, e := os.Stat(s.Path + suffix)
		if e != nil {
			return 0
		}
		return info.Size()
	}
	checkpoint := func() {
		if _, err := s.DB.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			t.Fatal(err)
		}
	}
	checkpoint()
	base := size("")
	var peak int64
	begin := time.Now()
	batch := make([]logEntry, 256)
	for i := 0; i < n; i++ {
		upstream := "1.1.1.1:53"
		if i%4 == 0 {
			upstream = ""
		}
		batch[i%256] = logEntry{timestamp: start.Add(time.Duration(i) * 11 * time.Second), clientIP: fmt.Sprintf("192.0.2.%d", i%64+1), domain: fmt.Sprintf("host-%04d.example", i%2048), queryType: []string{"A", "AAAA", "HTTPS"}[i%3], observed: true, upstream: upstream, rcode: "NOERROR", latencyMS: 2.5}
		if i%256 == 255 {
			if err := tail.insertBatch(ctx, batch); err != nil {
				t.Fatal(err)
			}
			peak = max(peak, size("-wal"))
		}
	}
	checkpoint()
	elapsed := time.Since(begin)
	before := size("")
	if rows, err := s.DB.Query("SELECT name,pgsize FROM dbstat('main',1) ORDER BY pgsize DESC LIMIT 20"); err == nil {
		for rows.Next() {
			var object string
			var bytes int64
			if err := rows.Scan(&object, &bytes); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s=%d", object, bytes)
		}
		rows.Close()
		sqlFile, err := os.ReadFile("../../tools/storage-audit.sql")
		if err != nil {
			t.Fatal(err)
		}
		conn, err := s.DB.Conn(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range strings.Split(string(sqlFile), ";") {
			if strings.TrimSpace(statement) == "" {
				continue
			}
			if _, err := conn.ExecContext(ctx, statement); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := conn.ExecContext(ctx, "PRAGMA query_only=OFF"); err != nil {
			t.Fatal(err)
		}
		conn.Close()
	}
	var indexes, meta int
	if e := s.DB.QueryRow("SELECT count(*) FROM pragma_index_list('dns_queries')").Scan(&indexes); e != nil {
		t.Fatal(e)
	}
	if e := s.DB.QueryRow("SELECT sum(length(decision_metadata)) FROM dns_queries").Scan(&meta); e != nil {
		t.Fatal(e)
	}
	t.Logf("rows=%d indexes=%d base=%d DB=%d growth=%d metadata=%d sampled WAL peak=%d insert incl checkpoint=%s", n, indexes, base, before, before-base, meta, peak, elapsed)
	for _, q := range []string{"SELECT sum(id) FROM (SELECT id FROM dns_queries ORDER BY timestamp DESC,id DESC LIMIT 50)", "SELECT count(*) FROM dns_queries WHERE domain='host-0101.example'", "SELECT count(*) FROM dns_queries WHERE client_ip='192.0.2.23'", "SELECT count(*) FROM dns_queries WHERE action='blocked' AND timestamp>=?"} {
		args := []any{}
		if q[len(q)-1] == '?' {
			args = append(args, start.Format(time.RFC3339))
		}
		first := time.Now()
		for i := 0; i < 500; i++ {
			var v int
			if e := s.DB.QueryRow(q, args...).Scan(&v); e != nil {
				t.Fatal(e)
			}
		}
		t.Log(q, time.Since(first)/500)
	}
	begin = time.Now()
	r, e := retention.Prune(ctx, s, 7, false)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("pruned=%d time=%s DB=%d WAL=%d", r.QueriesDeleted, time.Since(begin), size(""), size("-wal"))
	checkpoint()
	stats, e := retention.Snapshot(ctx, s)
	if e != nil {
		t.Fatal(e)
	}
	t.Logf("post-checkpoint DB=%d reusable=%d", size(""), stats.DatabaseReclaimableBytes)
	begin = time.Now()
	if _, e := retention.Prune(ctx, s, 7, true); e != nil {
		t.Fatal(e)
	}
	checkpoint()
	t.Logf("compact=%s final DB=%d reclaimed=%d", time.Since(begin), size(""), before-size(""))

	// Measure a completed, checkpointed synthetic image. Keep the recovery
	// format unchanged and discard compressed output instead of writing it.
	f, err := os.Open(s.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var compressed compressedBytes
	out, _ := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
	begin = time.Now()
	input, err := io.Copy(out, f)
	if err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	t.Logf("gzip input=%d output=%d elapsed=%s", input, compressed, time.Since(begin))
}

type compressedBytes int64

func (b *compressedBytes) Write(p []byte) (int, error) {
	*b += compressedBytes(len(p))
	return len(p), nil
}
