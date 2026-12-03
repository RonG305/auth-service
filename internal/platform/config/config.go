package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"
)

type Config struct {
	DB   DBConfig
	HTTP HTTPConfig
}

type DBConfig struct {
	URL              string
	MaxConns         int32
	MinConns         int32
	ConnMaxlLifetime time.Duration
	ConnMaxIdleTime  time.Duration
}

type HTTPConfig struct {
	Address     string
	ReadTimeout time.Duration
}

func Load() (Config, error) {
	var errs []error

	if err := LoadEnvFile(getString("ENV_FILE", DefaultEnvFile)); err != nil {
		errs = append(errs, err)
	}

	cfg := Config{
		DB: DBConfig{
			URL:              os.Getenv("DATABASE_URL"),
			MaxConns:         getInt32("DB_MAX_CONNS", 10, &errs),
			MinConns:         getInt32("DB_MIN_CONNS", 2, &errs),
			ConnMaxlLifetime: getDuration("DB_CONNS_MAX_LIFETIME", time.Hour, &errs),
			ConnMaxIdleTime:  getDuration("DB_CONN_IDLE_TIME", 5*time.Minute, &errs),
		},

		HTTP: HTTPConfig{
			Address:     getString("HTTP_ADDRESS", ":8080"),
			ReadTimeout: getDuration("HTTP_READ_TIMEOUT", 5*time.Second, &errs),
		},
	}

	if cfg.DB.URL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}

	if cfg.DB.MaxConns < 1 {
		errs = append(errs, errors.New("DB_MAX_CONNS must be at least 1"))
	}

	if cfg.DB.MinConns < 0 || cfg.DB.MinConns > cfg.DB.MaxConns {
		errs = append(errs, errors.New("DB_MIN_CONNS must be between 0 and DB_MAX_CONNS"))
	}

	if err := errors.Join(errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration:\n%w", err)
	}

	return cfg, nil
}

func getString(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getInt32(key string, fallback int32, errs *[]error) int32 {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}

	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s=%q is not a valid integer", key, v))
		return fallback
	}

	return int32(n)
}

func getDuration(key string, fallback time.Duration, errs *[]error) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}

	d, err := time.ParseDuration(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s=%q is not a valid duration (use 30s, 5m, 1h)", key, v))
	}
	return d
}
