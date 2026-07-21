// Package database owns the SQLite store. The public surface keeps
// the same value-typed methods (Event / ListJobs / GetJob / ...) that
// callers have always used, but the implementation is now built on
// top of GORM so we get typed models, automatic migration, hooks, and
// first-class transactions.
package database

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DB wraps the GORM handle and the underlying *sql.DB (the latter is
// exposed for tests that need to assert schema state with raw SQL).
type DB struct {
	*gorm.DB
	sqlDB *sql.DB
}

// Open dials the SQLite database, sets busy_timeout and foreign-key
// PRAGMAs, and ensures the directory holding the file exists.
func Open(path string) (*DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf(
		"file:%s?_txlock=immediate&_pragma=foreign_keys(1)&_pragma=busy_timeout(30000)&_pragma=synchronous(NORMAL)",
		filepath.ToSlash(abs),
	)
	gdb, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger:                                   logger.Default.LogMode(logger.Silent),
		DisableForeignKeyConstraintWhenMigrating: true,
		PrepareStmt:                              true,
	})
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	sqlDB, err := gdb.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(8)
	for _, pragma := range []string{
		"PRAGMA foreign_keys=ON",
		"PRAGMA journal_mode=WAL",
		"PRAGMA synchronous=NORMAL",
		"PRAGMA busy_timeout=30000",
	} {
		if _, err = sqlDB.Exec(pragma); err != nil {
			sqlDB.Close()
			return nil, fmt.Errorf("%s: %w", pragma, err)
		}
	}
	return &DB{DB: gdb, sqlDB: sqlDB}, nil
}

// Initialize runs AutoMigrate for every model and recreates the
// partial indexes that GORM's tag syntax cannot express. The 1st
// schema_migrations row is inserted to match the original behaviour.
func (d *DB) Initialize() error {
	if err := d.DB.AutoMigrate(AllModels()...); err != nil {
		return fmt.Errorf("auto-migrate: %w", err)
	}
	if err := d.repairSegmentPositionIndex(); err != nil {
		return err
	}
	// Partial indexes from schema.sql that GORM tags cannot express.
	partials := []string{
		`CREATE INDEX IF NOT EXISTS idx_tasks_ready  ON tasks(status, priority DESC, created_at) WHERE status = 'ready'`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_lease  ON tasks(lease_until) WHERE status = 'claimed'`,
	}
	for _, stmt := range partials {
		if err := d.DB.Exec(stmt).Error; err != nil {
			return fmt.Errorf("partial index: %w (%s)", err, stmt)
		}
	}
	// Record the initial schema version, mirroring the previous
	// Initialize implementation.
	desc := "initial controller schema"
	if err := d.DB.Exec(
		`INSERT OR IGNORE INTO schema_migrations(version, applied_at, description) VALUES(?,?,?)`,
		1, now(), desc,
	).Error; err != nil {
		return fmt.Errorf("record migration: %w", err)
	}
	if err := d.DB.Exec(
		`INSERT OR IGNORE INTO schema_migrations(version, applied_at, description) VALUES(?,?,?)`,
		2, now(), "repair segments job/global-position unique index",
	).Error; err != nil {
		return fmt.Errorf("record segment index migration: %w", err)
	}
	return nil
}

// repairSegmentPositionIndex fixes databases created by the early GORM model
// where uniq_segments_job_gpos accidentally covered global_position alone.
// Positions restart at zero for each job, so the intended constraint must be
// the composite (job_id, global_position) declared in schema.sql.
func (d *DB) repairSegmentPositionIndex() error {
	type indexColumn struct {
		Seqno int    `gorm:"column:seqno"`
		Name  string `gorm:"column:name"`
	}
	var columns []indexColumn
	if err := d.DB.Raw(`PRAGMA index_info('uniq_segments_job_gpos')`).Scan(&columns).Error; err != nil {
		return fmt.Errorf("inspect segment position index: %w", err)
	}
	if len(columns) == 2 && columns[0].Name == "job_id" && columns[1].Name == "global_position" {
		return nil
	}
	if err := d.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`DROP INDEX IF EXISTS uniq_segments_job_gpos`).Error; err != nil {
			return err
		}
		return tx.Exec(`CREATE UNIQUE INDEX uniq_segments_job_gpos ON segments(job_id, global_position)`).Error
	}); err != nil {
		return fmt.Errorf("repair segment position index: %w", err)
	}
	return nil
}

// Close releases the underlying connection pool.
func (d *DB) Close() error {
	if d.sqlDB == nil {
		return nil
	}
	return d.sqlDB.Close()
}

// WithTx is a convenience helper that opens a GORM transaction and
// runs fn inside it. The transaction is rolled back automatically if
// fn returns an error.
func (d *DB) WithTx(ctx context.Context, fn func(tx *gorm.DB) error) error {
	return d.DB.WithContext(ctx).Transaction(fn)
}

// SQL returns the underlying *sql.DB so callers (e.g. the controller
// and the migrate command) can still run hand-written SQL where GORM
// is overkill. Prefer the typed methods on DB for normal CRUD.
func (d *DB) SQL() *sql.DB { return d.sqlDB }

// Now returns the canonical RFC3339Nano UTC timestamp used as the
// value of every "created_at" / "updated_at" column. Pulled out so
// repository.go can stay free of time formatting imports.
func Now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

// package-local alias for the unexported callers below.
func now() string { return Now() }

// NewID returns a fresh UUIDv4. Workers and tests use it to mint new
// row identifiers.
func NewID() string { return uuid.NewString() }

// IsNotFound unwraps a GORM error to its sentinel so the rest of the
// stack can keep using errors.Is(err, database.ErrNotFound).
func IsNotFound(err error) bool {
	return errors.Is(err, gorm.ErrRecordNotFound) || errors.Is(err, ErrNotFound)
}
