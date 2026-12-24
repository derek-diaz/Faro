package retention

import (
	"context"
	"os"
	"path/filepath"

	"github.com/derek/faro/internal/db"
)

type Usage struct {
	Space            db.Space             `json:"space"`
	Monitor          db.Monitor           `json:"monitor"`
	Policy           db.StoragePolicy     `json:"policy"`
	Total            int64                `json:"total_bytes"`
	DBFile           int64                `json:"file_bytes"`
	WAL              int64                `json:"wal_bytes"`
	Logs             int64                `json:"log_bytes"`
	Cache            int64                `json:"cache_bytes"`
	BackupBytes      int64                `json:"backup_bytes"`
	Backups          []db.MigrationBackup `json:"backups"`
	DestinationError string               `json:"destination_error,omitempty"`
	Incomplete       bool                 `json:"incomplete"`
	Redundant        int                  `json:"redundant_indexes"`
}

func iconDir(s *db.Store) string {
	if v := os.Getenv("FARO_FAVICON_DIR"); v != "" {
		return v
	}
	return filepath.Join(s.Directory(), "favicons")
}
func (u *Usage) populate(ctx context.Context, s *db.Store) error {
	var err error
	u.Policy, err = s.StoragePolicy(ctx)
	if err != nil {
		return err
	}
	u.Space, err = db.DiskSpace(s.Directory())
	u.Incomplete = err != nil
	u.Monitor = s.Monitor()
	u.DBFile = db.FileSize(s.Path)
	u.WAL = db.FileSize(s.Path + "-wal")
	u.Backups, err = s.MigrationBackups(ctx, u.Policy)
	if err != nil {
		u.DestinationError = err.Error()
		u.Incomplete = true
	}
	for _, b := range u.Backups {
		u.BackupBytes += b.Bytes
	}
	for name := range prefixIndexes {
		var n int
		if err := s.DB.QueryRowContext(ctx, "SELECT count(*) FROM pragma_index_list('dns_queries') WHERE name=?", "idx_dns_queries_"+name).Scan(&n); err != nil {
			return err
		}
		u.Redundant += n
	}
	// Count dedicated Faro paths once. Do not walk unrelated host directories.
	seen := map[string]bool{}
	add := func(path string) int64 {
		path = filepath.Clean(path)
		st, e := os.Lstat(path)
		if e != nil {
			if !os.IsNotExist(e) {
				u.Incomplete = true
			}
			return 0
		}
		if !st.Mode().IsRegular() {
			return 0
		}
		if !seen[path] {
			u.Total += st.Size()
			seen[path] = true
		}
		return st.Size()
	}
	scan := func(dir, pattern string) int64 {
		entries, e := os.ReadDir(dir)
		if e != nil && !os.IsNotExist(e) {
			u.Incomplete = true
		}
		var bytes int64
		for _, f := range entries {
			if ok, _ := filepath.Match(pattern, f.Name()); ok {
				bytes += add(filepath.Join(dir, f.Name()))
			}
		}
		return bytes
	}
	log := os.Getenv("FARO_COREDNS_LOG_PATH")
	if log == "" {
		log = filepath.Join(s.Directory(), "logs", "query.log")
	}
	u.Logs = scan(filepath.Dir(log), filepath.Base(log)+"*")
	u.Cache = scan(iconDir(s), "*.ico")
	core := os.Getenv("FARO_COREDNS_CONFIG_DIR")
	if core == "" {
		core = filepath.Join(s.Directory(), "coredns")
	}
	scan(core, "*")
	scan(s.Directory(), filepath.Base(s.Path)+"*")
	scan(s.Directory(), "faro-*")
	add(filepath.Join(s.Directory(), "device-catalog.json"))
	if dir, err := s.BackupDirectory(); err == nil {
		for _, b := range u.Backups {
			add(filepath.Join(dir, b.Name))
		}
	}
	return nil
}
