package database

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/RonG305/auth-service/internal/platform/config"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Connect to DB
func Connect(ctx context.Context, cfg config.DBConfig) (*pgxpool.Pool, error) {
  poolConfig, err := parseURL(cfg.URL)

  if err != nil {
    return  nil, err
  }

  applyPoolSize(poolConfig, cfg)
  applySessionSettings(poolConfig)

  pool, err := createPool(ctx, poolConfig)
  if err != nil {
    return  nil, err
  }

  if err := ping(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}

  slog.Info("database: connected",
		"host", poolConfig.ConnConfig.Host,
		"database", poolConfig.ConnConfig.Database,
		"max_conns", poolConfig.MaxConns,
	)
	return pool, nil
}

// Parse url
func parseURL(url string) (*pgxpool.Config, error) {
	poolCfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		// Don't print the URL: it contains the password.
		return nil, fmt.Errorf("database url parse error: %w", err)
	}

	slog.Debug("database: parsed url",
		"host", poolCfg.ConnConfig.Host,
		"port", poolCfg.ConnConfig.Port,
		"database", poolCfg.ConnConfig.Database,
		"user", poolCfg.ConnConfig.User,
	)
	return poolCfg, nil
}

// Pool size
func applyPoolSize(poolConfig *pgxpool.Config, cfg config.DBConfig) {
	poolConfig.MaxConns = cfg.MaxConns
	poolConfig.MinConns = cfg.MinConns

	poolConfig.MaxConnLifetime = cfg.ConnMaxlLifetime
	poolConfig.MaxConnLifetimeJitter = cfg.ConnMaxlLifetime / 10
	poolConfig.MaxConnIdleTime = cfg.ConnMaxIdleTime
	poolConfig.HealthCheckPeriod = 30 * time.Second

	slog.Debug("database : pool size",
		"max", poolConfig.MaxConns,
		"min", poolConfig.MinConns,
		"lifetime", poolConfig.MaxConnLifetime,
		"idle", poolConfig.MaxConnIdleTime,
	)

}

// settings session
func applySessionSettings(poolConfig *pgxpool.Config) {
	conn := poolConfig.ConnConfig

	conn.ConnectTimeout = 5 * time.Second
	conn.RuntimeParams["application_name"] = "auth-service"
	conn.RuntimeParams["statement_timeout"] = "5000"
	conn.RuntimeParams["timezone"] = "UTC"

}

// Create pool
func createPool(ctx context.Context, poolConfig *pgxpool.Config) (*pgxpool.Pool, error) {
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)

	if err != nil {
		return nil, fmt.Errorf("Failed to create database pool: %w", err)
	}

	return pool, nil

}

// Check accessibility
func ping(ctx context.Context, pool *pgxpool.Pool) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := pool.Ping(ctx); err != nil {
		return fmt.Errorf("Database is unreachable %w", err)
	}
	return nil
}

// Database Transaction lifecycle

func WithTx(ctx context.Context, pool *pgxpool.Pool, fn func(tx pgx.Tx) error) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("Transaction initiation failed: %w", err)
	}

	defer tx.Rollback(ctx)

	if err := fn(tx); err != nil {
		return err
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("transaction commit failed : %w", err)
	}

	return nil

}

// Errors Mapping
var (
	ErrNotFound   = errors.New("Record not found")
	ErrConflict = errors.New("Record already exist")
	ErrInvalid    = errors.New("Value violates database rule")
	ErrReference  = errors.New("Referenced record does not exist")
)

const (
	codeUniqueViolation     = "23505"

	codeCheckViolation      = "23514"
	codeForeignKeyViolation = "23503"
)

type ConstraintError struct {
	Err        error
	Constraint string
}

func (e *ConstraintError) Error() string {
	return fmt.Sprintf("%v (%s)", e.Err, e.Constraint)
}

func (e *ConstraintError) Unwrap() error {
	return e.Err
}

func MapError(err error) error {
	if err == nil {
		return nil
	}

	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}

  var pgErr *pgconn.PgError

  if errors.As(err, &pgErr) {
    switch pgErr.Code {
		case codeUniqueViolation:
			return &ConstraintError{Err: ErrConflict, Constraint: pgErr.ConstraintName}
		case codeCheckViolation:
			return &ConstraintError{Err: ErrInvalid, Constraint: pgErr.ConstraintName}
		case codeForeignKeyViolation:
			return &ConstraintError{Err: ErrReference, Constraint: pgErr.ConstraintName}
		}
  }
 return  err
}
