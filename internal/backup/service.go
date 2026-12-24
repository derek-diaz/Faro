package backup

import (
	"archive/zip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/derek/faro/internal/db"
	faroversion "github.com/derek/faro/internal/version"
	"github.com/mattn/go-sqlite3"
	"golang.org/x/crypto/argon2"
)

const (
	FormatVersion       = 1
	MinPassphraseLength = 12
	MaxPassphraseLength = 1024
	maxDatabaseBytes    = 4 << 30
	MaxUploadBytes      = maxDatabaseBytes + (64 << 20)
	chunkSize           = 1 << 20
	magic               = "FAROBKP1"
	databaseFilename    = "faro.db"
)

var ErrInvalidBackup = errors.New("backup is invalid, corrupted, or protected by a different passphrase")

func noopCleanup() {
	// The operation failed before a temporary directory was created.
}

var restoreTables = []string{
	"settings",
	"dns_records",
	"blocklists",
	"blocklist_entries",
	"protection_profiles",
	"protection_blocklists",
	"protection_allow_entries",
	"protection_block_entries",
	"devices",
	"device_addresses",
	"device_identifiers",
	"device_protection_memberships",
	"device_protection_assignments",
	"allowlist_entries",
	"manual_block_entries",
	"dns_queries",
	"device_aliases",
	"events",
	"domain_favicons",
	"users",
	"notification_states",
}

var deleteTables = []string{
	"troubleshooting_exceptions",
	"notification_states",
	"auth_sessions",
	"device_protection_memberships",
	"device_identifiers",
	"device_addresses",
	"device_protection_assignments",
	"protection_block_entries",
	"protection_allow_entries",
	"protection_blocklists",
	"blocklist_entries",
	"domain_favicons",
	"events",
	"device_aliases",
	"dns_queries",
	"devices",
	"manual_block_entries",
	"allowlist_entries",
	"protection_profiles",
	"blocklists",
	"dns_records",
	"settings",
	"users",
}

// A failed restore must also recover tables that are intentionally excluded
// from portable backups but are deleted indirectly by foreign-key cascades.
var rollbackDeleteTables = append([]string{
	"device_dns_pauses",
	"device_classifications",
	"unifi_client_snapshots",
	"device_names",
}, deleteTables...)

var rollbackRestoreTables = append(append([]string(nil), restoreTables...),
	"device_dns_pauses",
	"troubleshooting_exceptions",
	"device_names",
	"unifi_client_snapshots",
	"device_classifications",
	"auth_sessions",
)

type Manifest struct {
	FormatVersion      int      `json:"format_version"`
	ApplicationVersion string   `json:"application_version,omitempty"`
	SchemaVersion      int      `json:"schema_version,omitempty"`
	CreatedAt          string   `json:"created_at"`
	DatabaseBytes      int64    `json:"database_bytes"`
	Excluded           []string `json:"excluded"`
}

type Service struct {
	store *db.Store
	mu    sync.Mutex
}

// RestoreTransaction keeps the database state from immediately before a
// restore until the caller confirms that dependent runtime configuration has
// accepted the restored data.
type RestoreTransaction struct {
	service      *Service
	previousPath string
	tempDir      string
	mu           sync.Mutex
	active       bool
}

func NewService(store *db.Store) *Service {
	return &Service{store: store}
}

// Create writes a consistent, encrypted backup to a temporary file. The caller
// owns the returned cleanup function.
func (service *Service) Create(ctx context.Context, passphrase string) (string, Manifest, func(), error) {
	if err := validatePassphrase(passphrase); err != nil {
		return "", Manifest{}, noopCleanup, err
	}
	service.mu.Lock()
	defer service.mu.Unlock()

	bytes, err := service.store.DatabaseSize(ctx)
	if err != nil {
		return "", Manifest{}, noopCleanup, err
	}
	if bytes > maxDatabaseBytes {
		return "", Manifest{}, noopCleanup, errors.New("database exceeds the 4 GiB portable backup limit; use an offline SQLite backup")
	}
	if err := db.RequireSpace(os.TempDir(), 3*bytes); err != nil {
		return "", Manifest{}, noopCleanup, err
	}
	tempDir, err := os.MkdirTemp("", "faro-backup-")
	if err != nil {
		return "", Manifest{}, noopCleanup, err
	}
	cleanup := func() { _ = os.RemoveAll(tempDir) }
	databasePath := filepath.Join(tempDir, databaseFilename)
	if err := snapshotDatabase(ctx, service.store.DB, databasePath); err != nil {
		cleanup()
		return "", Manifest{}, noopCleanup, fmt.Errorf("snapshot database: %w", err)
	}
	if err := scrubSnapshot(databasePath); err != nil {
		cleanup()
		return "", Manifest{}, noopCleanup, fmt.Errorf("prepare snapshot: %w", err)
	}
	info, err := os.Stat(databasePath)
	if err != nil {
		cleanup()
		return "", Manifest{}, noopCleanup, err
	}
	if info.Size() > maxDatabaseBytes {
		cleanup()
		return "", Manifest{}, noopCleanup, errors.New("database is too large for a portable Faro backup")
	}
	manifest := Manifest{
		FormatVersion:      FormatVersion,
		ApplicationVersion: faroversion.Number,
		SchemaVersion:      db.CurrentSchemaVersion,
		CreatedAt:          time.Now().UTC().Format(time.RFC3339),
		DatabaseBytes:      info.Size(),
		Excluded:           []string{"temporary troubleshooting exceptions", "auth_sessions", "redundancy pairing secrets and node membership", "integration credentials and derived router observations", "favicon cache files", "raw query-log buffer", "query-log ingestion checkpoints"},
	}
	archivePath := filepath.Join(tempDir, "payload.zip")
	if err := writeArchive(archivePath, databasePath, manifest); err != nil {
		cleanup()
		return "", Manifest{}, noopCleanup, err
	}
	encryptedPath := filepath.Join(tempDir, "faro-backup.faro-backup")
	if err := encryptFile(archivePath, encryptedPath, passphrase); err != nil {
		cleanup()
		return "", Manifest{}, noopCleanup, err
	}
	_ = os.Remove(archivePath)
	_ = os.Remove(databasePath)
	return encryptedPath, manifest, cleanup, nil
}

func (service *Service) Restore(ctx context.Context, encrypted io.Reader, passphrase string) (Manifest, error) {
	manifest, transaction, err := service.BeginRestore(ctx, encrypted, passphrase)
	if err != nil {
		return Manifest{}, err
	}
	transaction.Commit()
	return manifest, nil
}

// BeginRestore validates and applies a backup while retaining a private
// snapshot of the previous live database. The caller must call Commit after
// dependent services accept the restored state, or Rollback on failure.
func (backupService *Service) BeginRestore(ctx context.Context, encrypted io.Reader, passphrase string) (Manifest, *RestoreTransaction, error) {
	if err := validatePassphrase(passphrase); err != nil {
		return Manifest{}, nil, err
	}
	backupService.mu.Lock()
	locked := true
	defer func() {
		if locked {
			backupService.mu.Unlock()
		}
	}()

	tempDir, err := os.MkdirTemp("", "faro-restore-")
	if err != nil {
		return Manifest{}, nil, err
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.RemoveAll(tempDir)
		}
	}()
	live, err := backupService.store.DatabaseSize(ctx)
	if err != nil {
		return Manifest{}, nil, err
	}
	if err := db.RequireSpace(tempDir, live); err != nil {
		return Manifest{}, nil, err
	}
	archivePath := filepath.Join(tempDir, "payload.zip")
	if err := decryptToFile(encrypted, archivePath, passphrase); err != nil {
		return Manifest{}, nil, ErrInvalidBackup
	}
	databasePath := filepath.Join(tempDir, databaseFilename)
	manifest, err := extractArchive(archivePath, databasePath)
	if err != nil {
		return Manifest{}, nil, ErrInvalidBackup
	}
	if manifest.FormatVersion != FormatVersion {
		return Manifest{}, nil, fmt.Errorf("unsupported backup format version %d", manifest.FormatVersion)
	}
	if err := prepareRestoreDatabase(databasePath); err != nil {
		return Manifest{}, nil, fmt.Errorf("validate backup database: %w", ErrInvalidBackup)
	}
	if err := db.RequireSpace(tempDir, live); err != nil {
		return Manifest{}, nil, err
	}
	previousPath := filepath.Join(tempDir, "previous.db")
	if err := snapshotDatabase(ctx, backupService.store.DB, previousPath); err != nil {
		return Manifest{}, nil, fmt.Errorf("snapshot database before restore: %w", err)
	}
	if err := db.RequireSpace(backupService.store.Directory(), live+db.FileSize(databasePath)); err != nil {
		return Manifest{}, nil, err
	}
	if err := restoreDatabase(ctx, backupService.store.DB, databasePath); err != nil {
		return Manifest{}, nil, fmt.Errorf("restore database: %w", err)
	}
	transaction := &RestoreTransaction{
		service:      backupService,
		previousPath: previousPath,
		tempDir:      tempDir,
		active:       true,
	}
	locked = false
	cleanup = false
	return manifest, transaction, nil
}

// Commit accepts the restored database and releases its private rollback
// snapshot.
func (restoreTransaction *RestoreTransaction) Commit() {
	_ = restoreTransaction.finish(nil)
}

// Rollback replaces every table affected directly or through cascading
// deletes during restore with the pre-restore snapshot.
func (restoreTransaction *RestoreTransaction) Rollback(ctx context.Context) error {
	return restoreTransaction.finish(func() error {
		if err := restoreDatabaseTables(ctx, restoreTransaction.service.store.DB, restoreTransaction.previousPath, rollbackRestoreTables, rollbackDeleteTables); err != nil {
			return fmt.Errorf("restore previous database snapshot: %w", err)
		}
		if err := integrityCheck(restoreTransaction.service.store.DB); err != nil {
			return fmt.Errorf("validate rolled back database: %w", err)
		}
		return nil
	})
}

func (restoreTransaction *RestoreTransaction) finish(action func() error) error {
	restoreTransaction.mu.Lock()
	defer restoreTransaction.mu.Unlock()
	if !restoreTransaction.active {
		return nil
	}
	var err error
	if action != nil {
		err = action()
	}
	restoreTransaction.active = false
	_ = os.RemoveAll(restoreTransaction.tempDir)
	restoreTransaction.service.mu.Unlock()
	return err
}

func validatePassphrase(passphrase string) error {
	if len(passphrase) < MinPassphraseLength {
		return fmt.Errorf("backup passphrase must be at least %d characters", MinPassphraseLength)
	}
	if len(passphrase) > MaxPassphraseLength {
		return errors.New("backup passphrase is too long")
	}
	return nil
}

func snapshotDatabase(ctx context.Context, source *sql.DB, destinationPath string) error {
	destination, err := sql.Open("sqlite3", destinationPath+"?_foreign_keys=on&_busy_timeout=5000")
	if err != nil {
		return err
	}
	defer func() { _ = destination.Close() }()
	sourceConn, err := source.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = sourceConn.Close() }()
	destinationConn, err := destination.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = destinationConn.Close() }()
	return backupSQLiteConnections(sourceConn, destinationConn)
}

func backupSQLiteConnections(sourceConn, destinationConn *sql.Conn) error {
	return sourceConn.Raw(func(sourceDriver any) error {
		src, ok := sourceDriver.(*sqlite3.SQLiteConn)
		if !ok {
			return errors.New("unexpected SQLite source connection")
		}
		return destinationConn.Raw(func(destinationDriver any) error {
			dst, ok := destinationDriver.(*sqlite3.SQLiteConn)
			if !ok {
				return errors.New("unexpected SQLite destination connection")
			}
			return runSQLiteBackup(dst, src)
		})
	})
}

func runSQLiteBackup(destination, source *sqlite3.SQLiteConn) error {
	backup, err := destination.Backup("main", source, "main")
	if err != nil {
		return err
	}
	done, stepErr := backup.Step(-1)
	closeErr := backup.Finish()
	if stepErr != nil {
		return stepErr
	}
	if closeErr != nil {
		return closeErr
	}
	if !done {
		return errors.New("SQLite backup did not complete")
	}
	return nil
}

func scrubSnapshot(path string) error {
	database, err := sql.Open("sqlite3", path+"?_foreign_keys=on&_busy_timeout=5000")
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	if _, err := database.Exec(`DELETE FROM auth_sessions WHERE 1 = 1; DELETE FROM troubleshooting_exceptions WHERE 1 = 1; DELETE FROM query_log_progress`); err != nil {
		return err
	}
	if _, err := database.Exec(`
		DELETE FROM redundancy_nodes WHERE 1 = 1;
		DELETE FROM redundancy_snapshots WHERE 1 = 1;
		UPDATE redundancy_state
		SET role = 'standalone',
		    home_id = '',
		    node_id = lower(hex(randomblob(16))),
		    node_name = 'Primary Faro',
		    controller_url = '',
		    secret_ciphertext = '',
		    config_revision = 0,
		    last_sync_at = NULL,
		    last_error = '',
		    updated_at = CURRENT_TIMESTAMP
		WHERE id = 1;
	`); err != nil {
		return err
	}
	return integrityCheck(database)
}

func writeArchive(archivePath, databasePath string, manifest Manifest) error {
	output, err := os.OpenFile(archivePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	archive := zip.NewWriter(output)
	manifestWriter, err := archive.CreateHeader(&zip.FileHeader{Name: "manifest.json", Method: zip.Deflate})
	if err == nil {
		err = json.NewEncoder(manifestWriter).Encode(manifest)
	}
	if err == nil {
		var databaseWriter io.Writer
		databaseWriter, err = archive.CreateHeader(&zip.FileHeader{Name: databaseFilename, Method: zip.Deflate})
		if err == nil {
			database, openErr := os.Open(databasePath)
			err = openErr
			if err == nil {
				_, copyErr := io.Copy(databaseWriter, database)
				closeErr := database.Close()
				if copyErr != nil {
					err = copyErr
				} else {
					err = closeErr
				}
			}
		}
	}
	closeArchiveErr := archive.Close()
	closeFileErr := output.Close()
	if err != nil {
		return err
	}
	if closeArchiveErr != nil {
		return closeArchiveErr
	}
	return closeFileErr
}

func extractArchive(archivePath, databasePath string) (Manifest, error) {
	reader, err := zip.OpenReader(archivePath)
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = reader.Close() }()
	var manifest Manifest
	foundManifest := false
	foundDatabase := false
	for _, file := range reader.File {
		switch file.Name {
		case "manifest.json":
			if foundManifest {
				return Manifest{}, ErrInvalidBackup
			}
			if err := readManifestEntry(file, &manifest); err != nil {
				return Manifest{}, err
			}
			foundManifest = true
		case databaseFilename:
			if foundDatabase {
				return Manifest{}, ErrInvalidBackup
			}
			if err := extractDatabaseEntry(file, databasePath); err != nil {
				return Manifest{}, err
			}
			foundDatabase = true
		}
	}
	if !foundManifest || !foundDatabase {
		return Manifest{}, ErrInvalidBackup
	}
	info, err := os.Stat(databasePath)
	if err != nil || info.Size() != manifest.DatabaseBytes {
		return Manifest{}, ErrInvalidBackup
	}
	return manifest, nil
}

func readManifestEntry(file *zip.File, manifest *Manifest) error {
	if file.UncompressedSize64 > 64<<10 {
		return ErrInvalidBackup
	}
	input, err := file.Open()
	if err != nil {
		return err
	}
	decodeErr := json.NewDecoder(io.LimitReader(input, 64<<10)).Decode(manifest)
	closeErr := input.Close()
	return errors.Join(decodeErr, closeErr)
}

func extractDatabaseEntry(file *zip.File, databasePath string) error {
	if file.UncompressedSize64 > maxDatabaseBytes {
		return ErrInvalidBackup
	}
	if err := db.RequireSpace(filepath.Dir(databasePath), int64(file.UncompressedSize64)); err != nil {
		return err
	}
	input, err := file.Open()
	if err != nil {
		return err
	}
	output, err := os.OpenFile(databasePath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return errors.Join(err, input.Close())
	}
	copied, copyErr := io.Copy(output, io.LimitReader(input, maxDatabaseBytes+1))
	if copied > maxDatabaseBytes {
		copyErr = ErrInvalidBackup
	}
	return errors.Join(copyErr, output.Close(), input.Close())
}

func prepareRestoreDatabase(path string) error {
	store, err := db.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = store.Close() }()
	return integrityCheck(store.DB)
}

func integrityCheck(database *sql.DB) error {
	var result string
	if err := database.QueryRow(`PRAGMA integrity_check`).Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return fmt.Errorf("SQLite integrity check failed: %s", result)
	}
	return nil
}

func restoreDatabase(ctx context.Context, live *sql.DB, sourcePath string) error {
	return restoreDatabaseTables(ctx, live, sourcePath, restoreTables, deleteTables)
}

func restoreDatabaseTables(ctx context.Context, live *sql.DB, sourcePath string, sourceTables, tablesToDelete []string) error {
	connection, err := live.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = connection.Close() }()
	if _, err := connection.ExecContext(ctx, `ATTACH DATABASE ? AS restore_source`, sourcePath); err != nil {
		return err
	}
	defer func() {
		_, _ = connection.ExecContext(context.Background(), `DETACH DATABASE restore_source`)
	}()
	if err := validateRestoreTables(ctx, connection, sourceTables); err != nil {
		return err
	}
	tx, err := connection.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := clearRestoreTables(ctx, tx, tablesToDelete); err != nil {
		return err
	}
	if err := copyRestoreTables(ctx, tx, sourceTables); err != nil {
		return err
	}
	if err := validateForeignKeys(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func validateRestoreTables(ctx context.Context, connection *sql.Conn, sourceTables []string) error {
	for _, table := range sourceTables {
		sourceType, err := restoreTableType(ctx, connection, table)
		if err != nil || sourceType != "table" {
			return fmt.Errorf("backup table %s is missing or invalid", table)
		}
		compatible, err := compatibleColumns(ctx, connection, table)
		if err != nil {
			return err
		}
		if !compatible {
			return fmt.Errorf("backup table %s is incompatible with this Faro version", table)
		}
	}
	return nil
}

func clearRestoreTables(ctx context.Context, tx *sql.Tx, tables []string) error {
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx, deleteRestoreTableQuery(table)); err != nil {
			return err
		}
	}
	return nil
}

func copyRestoreTables(ctx context.Context, tx *sql.Tx, tables []string) error {
	for _, table := range tables {
		if _, err := tx.ExecContext(ctx, copyRestoreTableQuery(table)); err != nil {
			return err
		}
	}
	return nil
}

func validateForeignKeys(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		return errors.New("restored database violates relational integrity")
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return nil
}

func restoreTableType(ctx context.Context, connection *sql.Conn, table string) (string, error) {
	query := fmt.Sprintf(`SELECT type FROM %s.sqlite_master WHERE name = ?`, quoteIdentifier("restore_source"))
	var sourceType string
	if err := connection.QueryRowContext(ctx, query, table).Scan(&sourceType); err != nil {
		return "", err
	}
	return sourceType, nil
}

func deleteRestoreTableQuery(table string) string {
	return fmt.Sprintf("DELETE FROM %s WHERE 1 = 1", quoteIdentifier(table))
}

func copyRestoreTableQuery(table string) string {
	quotedTable := quoteIdentifier(table)
	return fmt.Sprintf("INSERT INTO %s SELECT * FROM %s.%s", quotedTable, quoteIdentifier("restore_source"), quotedTable)
}

func compatibleColumns(ctx context.Context, connection *sql.Conn, table string) (bool, error) {
	mainColumns, err := tableColumns(ctx, connection, "main", table)
	if err != nil {
		return false, err
	}
	restoreColumns, err := tableColumns(ctx, connection, "restore_source", table)
	if err != nil {
		return false, err
	}
	return strings.Join(mainColumns, "\x00") == strings.Join(restoreColumns, "\x00") && len(mainColumns) > 0, nil
}

func tableColumns(ctx context.Context, connection *sql.Conn, schema, table string) ([]string, error) {
	rows, err := connection.QueryContext(ctx, `PRAGMA `+schema+`.table_info(`+table+`)`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var columns []string
	for rows.Next() {
		var cid int
		var name, kind string
		var notNull, primaryKey int
		var defaultValue any
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &primaryKey); err != nil {
			return nil, err
		}
		columns = append(columns, name)
	}
	return columns, rows.Err()
}

func encryptFile(sourcePath, destinationPath, passphrase string) error {
	source, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer func() { _ = source.Close() }()
	destination, err := os.OpenFile(destinationPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = encrypt(destination, source, passphrase)
	closeErr := destination.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func encrypt(destination io.Writer, source io.Reader, passphrase string) error {
	salt := make([]byte, 16)
	noncePrefix := make([]byte, 8)
	if _, err := rand.Read(salt); err != nil {
		return err
	}
	if _, err := rand.Read(noncePrefix); err != nil {
		return err
	}
	header := make([]byte, 0, len(magic)+1+len(salt)+len(noncePrefix))
	header = append(header, magic...)
	header = append(header, byte(FormatVersion))
	header = append(header, salt...)
	header = append(header, noncePrefix...)
	if _, err := destination.Write(header); err != nil {
		return err
	}
	aead, err := newAEAD(passphrase, salt)
	if err != nil {
		return err
	}
	buffer := make([]byte, chunkSize)
	for counter := uint32(0); ; counter++ {
		read, readErr := io.ReadFull(source, buffer)
		if readErr != nil && readErr != io.ErrUnexpectedEOF && readErr != io.EOF {
			return readErr
		}
		final := readErr == io.ErrUnexpectedEOF || readErr == io.EOF
		plain := make([]byte, read+1)
		if final {
			plain[0] = 1
		}
		copy(plain[1:], buffer[:read])
		sealed := aead.Seal(nil, nonce(noncePrefix, counter), plain, additionalData(counter))
		if err := binary.Write(destination, binary.BigEndian, uint32(len(sealed))); err != nil {
			return err
		}
		if _, err := destination.Write(sealed); err != nil {
			return err
		}
		if final {
			return nil
		}
	}
}

func decryptToFile(source io.Reader, destinationPath, passphrase string) error {
	destination, err := os.OpenFile(destinationPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	err = decrypt(destination, source, passphrase)
	closeErr := destination.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func decrypt(destination io.Writer, source io.Reader, passphrase string) error {
	header := make([]byte, len(magic)+1+16+8)
	if _, err := io.ReadFull(source, header); err != nil {
		return ErrInvalidBackup
	}
	if string(header[:len(magic)]) != magic || int(header[len(magic)]) != FormatVersion {
		return ErrInvalidBackup
	}
	salt := header[len(magic)+1 : len(magic)+1+16]
	noncePrefix := header[len(magic)+1+16:]
	aead, err := newAEAD(passphrase, salt)
	if err != nil {
		return err
	}
	for counter := uint32(0); ; counter++ {
		var length uint32
		if err := binary.Read(source, binary.BigEndian, &length); err != nil {
			return ErrInvalidBackup
		}
		if length < uint32(aead.Overhead()+1) || length > uint32(chunkSize+1+aead.Overhead()) {
			return ErrInvalidBackup
		}
		sealed := make([]byte, length)
		if _, err := io.ReadFull(source, sealed); err != nil {
			return ErrInvalidBackup
		}
		plain, err := aead.Open(nil, nonce(noncePrefix, counter), sealed, additionalData(counter))
		if err != nil || len(plain) == 0 || plain[0] > 1 {
			return ErrInvalidBackup
		}
		if _, err := destination.Write(plain[1:]); err != nil {
			return err
		}
		if plain[0] == 1 {
			var trailing [1]byte
			if read, trailingErr := source.Read(trailing[:]); read != 0 || (trailingErr != nil && trailingErr != io.EOF) {
				return ErrInvalidBackup
			}
			return nil
		}
	}
}

func newAEAD(passphrase string, salt []byte) (cipher.AEAD, error) {
	key := argon2.IDKey([]byte(passphrase), salt, 3, 64*1024, 4, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func nonce(prefix []byte, counter uint32) []byte {
	value := make([]byte, 12)
	copy(value, prefix)
	binary.BigEndian.PutUint32(value[8:], counter)
	return value
}

func additionalData(counter uint32) []byte {
	value := make([]byte, len(magic)+1+4)
	copy(value, magic)
	value[len(magic)] = byte(FormatVersion)
	binary.BigEndian.PutUint32(value[len(magic)+1:], counter)
	return value
}

func quoteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}
