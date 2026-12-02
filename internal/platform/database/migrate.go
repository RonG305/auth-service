package database

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// A fixed number that identifies "the migration lock" for this service.
const migrationLockID = 727001

type migration struct {
	Version string 
	SQL     string 
}


func Migrate(ctx context.Context, pool *pgxpool.Pool, files fs.FS) error {
	conn, err := pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("migrate: get connection: %w", err)
	}
	defer conn.Release()

	if err := takeLock(ctx, conn); err != nil {
		return err
	}
	defer releaseLock(conn)

	if err := createTrackingTable(ctx, conn); err != nil {
		return err
	}

	applied, err := loadAppliedVersions(ctx, conn)
	if err != nil {
		return err
	}

	pending, err := findPendingMigrations(files, applied)
	if err != nil {
		return err
	}
	if len(pending) == 0 {
		slog.Info("migrate: database is up to date")
		return nil
	}

	for _, m := range pending {
		if err := applyMigration(ctx, conn, m); err != nil {
			return err
		}
	}

	slog.Info("migrate: done", "applied", len(pending))
	return nil
}


func takeLock(ctx context.Context, conn *pgxpool.Conn) error {
	slog.Debug("migrate: waiting for lock")

	_, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockID)
	if err != nil {
		return fmt.Errorf("migrate step 1 (lock): %w", err)
	}
	return nil
}

func releaseLock(conn *pgxpool.Conn) {
	_, err := conn.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", migrationLockID)
	if err != nil {
		slog.Warn("migrate: could not release lock", "err", err)
	}
}



func createTrackingTable(ctx context.Context, conn *pgxpool.Conn) error {
	_, err := conn.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version    TEXT PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
		)`)
	if err != nil {
		return fmt.Errorf("migrate step 2 (create schema_migrations): %w", err)
	}
	return nil
}


func loadAppliedVersions(ctx context.Context, conn *pgxpool.Conn) (map[string]bool, error) {
	rows, err := conn.Query(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("migrate step 3 (read applied): %w", err)
	}
	defer rows.Close()

	applied := map[string]bool{}
	for rows.Next() {
		var version string
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("migrate step 3 (scan version): %w", err)
		}
		applied[version] = true
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrate step 3 (rows): %w", err)
	}

	slog.Debug("migrate: already applied", "count", len(applied))
	return applied, nil
}


func findPendingMigrations(files fs.FS, applied map[string]bool) ([]migration, error) {
	names, err := fs.Glob(files, "*.up.sql")
	if err != nil {
		return nil, fmt.Errorf("migrate step 4 (list files): %w", err)
	}
	sort.Strings(names) // 0001 runs before 0002

	var pending []migration
	for _, name := range names {
		version := strings.TrimSuffix(name, ".up.sql")
		if applied[version] {
			continue
		}

		content, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, fmt.Errorf("migrate step 4 (read %s): %w", name, err)
		}
		pending = append(pending, migration{Version: version, SQL: string(content)})
	}

	slog.Debug("migrate: pending", "count", len(pending))
	return pending, nil
}

func applyMigration(ctx context.Context, conn *pgxpool.Conn, m migration) error {
	slog.Info("migrate: applying", "version", m.Version)

	tx, err := conn.Begin(ctx)
	if err != nil {
		return fmt.Errorf("migrate %s: begin: %w", m.Version, err)
	}
	defer tx.Rollback(ctx) 

	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0"); err != nil {
		return fmt.Errorf("migrate %s: disable timeout: %w", m.Version, err)
	}

	if _, err := tx.Exec(ctx, m.SQL); err != nil {
		return fmt.Errorf("migrate %s: run SQL: %w", m.Version, err)
	}

	if _, err := tx.Exec(ctx,
		"INSERT INTO schema_migrations (version) VALUES ($1)", m.Version); err != nil {
		return fmt.Errorf("migrate %s: record version: %w", m.Version, err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("migrate %s: commit: %w", m.Version, err)
	}

	slog.Info("migrate: applied", "version", m.Version)
	return nil
}