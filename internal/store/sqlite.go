package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

var (
	ErrTokenNotFound = errors.New("API token not found in database")
	ErrAlreadySetup  = errors.New("initial setup has already been completed")
)

const DefaultProjectName = "servlab"

// Store owns the ServLab SQLite database. The database file is protected with
// owner-only permissions because app_settings contains the API bearer token.
type Store struct {
	db   *sql.DB
	path string
}

func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("database path must not be empty")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve database path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o700); err != nil {
		return nil, fmt.Errorf("create database directory: %w", err)
	}
	file, err := os.OpenFile(absPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create database file %q: %w", absPath, err)
	}
	if err := file.Close(); err != nil {
		return nil, fmt.Errorf("close new database file: %w", err)
	}
	if err := os.Chmod(absPath, 0o600); err != nil {
		return nil, fmt.Errorf("restrict database file permissions: %w", err)
	}

	db, err := sql.Open("sqlite", absPath)
	if err != nil {
		return nil, fmt.Errorf("open SQLite database: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.PingContext(context.Background()); err != nil {
		pingErr := fmt.Errorf("connect to SQLite database: %w", err)
		if closeErr := db.Close(); closeErr != nil {
			return nil, errors.Join(pingErr, fmt.Errorf("close SQLite database after connection failure: %w", closeErr))
		}
		return nil, pingErr
	}

	const schema = `CREATE TABLE IF NOT EXISTS app_settings (
		key TEXT PRIMARY KEY NOT NULL,
		value TEXT NOT NULL,
		updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`
	if _, err := db.ExecContext(context.Background(), schema); err != nil {
		schemaErr := fmt.Errorf("initialize SQLite schema: %w", err)
		if closeErr := db.Close(); closeErr != nil {
			return nil, errors.Join(schemaErr, fmt.Errorf("close SQLite database after initialization failure: %w", closeErr))
		}
		return nil, schemaErr
	}
	return &Store{db: db, path: absPath}, nil
}

func (s *Store) Path() string { return s.path }

func (s *Store) GetAPIToken(ctx context.Context) (string, error) {
	var token string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, "api_bearer_token").Scan(&token)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrTokenNotFound
	}
	if err != nil {
		return "", fmt.Errorf("read API token from database: %w", err)
	}
	return token, nil
}

func (s *Store) GetProjectName(ctx context.Context) (string, error) {
	var name string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, "project_name").Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return DefaultProjectName, nil
	}
	if err != nil {
		return "", fmt.Errorf("read project name from database: %w", err)
	}
	if strings.TrimSpace(name) == "" {
		return DefaultProjectName, nil
	}
	return name, nil
}

// CompleteSetup stores the first bearer token and project name together. It
// refuses to overwrite an existing token so an unauthenticated setup request
// cannot replace credentials after initialization.
func (s *Store) CompleteSetup(ctx context.Context, token, projectName string) (returnErr error) {
	token = strings.TrimSpace(token)
	projectName = strings.TrimSpace(projectName)
	if token == "" {
		return errors.New("API token must not be empty")
	}
	if projectName == "" {
		projectName = DefaultProjectName
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin initial setup transaction: %w", err)
	}
	defer func() {
		if rollbackErr := tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			returnErr = errors.Join(returnErr, fmt.Errorf("rollback initial setup transaction: %w", rollbackErr))
		}
	}()

	var existing string
	err = tx.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, "api_bearer_token").Scan(&existing)
	if err == nil {
		return ErrAlreadySetup
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("check initial setup state: %w", err)
	}
	settings := []struct{ key, value string }{
		{key: "api_bearer_token", value: token},
		{key: "project_name", value: projectName},
	}
	for _, setting := range settings {
		if _, err := tx.ExecContext(ctx, `INSERT INTO app_settings (key, value, updated_at) VALUES (?, ?, CURRENT_TIMESTAMP)`, setting.key, setting.value); err != nil {
			return fmt.Errorf("save initial setup setting %q: %w", setting.key, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("complete initial setup: %w", err)
	}
	if err := os.Chmod(s.path, 0o600); err != nil {
		return fmt.Errorf("restrict database file permissions: %w", err)
	}
	return nil
}

func (s *Store) SaveAPIToken(ctx context.Context, token string) error {
	if strings.TrimSpace(token) == "" {
		return errors.New("refusing to save an empty API token")
	}
	const query = `INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`
	if _, err := s.db.ExecContext(ctx, query, "api_bearer_token", token); err != nil {
		return fmt.Errorf("save API token to database: %w", err)
	}
	if err := os.Chmod(s.path, 0o600); err != nil {
		return fmt.Errorf("restrict database file permissions: %w", err)
	}
	return nil
}

func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("close SQLite database: %w", err)
	}
	return nil
}
