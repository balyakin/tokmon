package store

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("create db directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := applyPragmas(ctx, db); err != nil {
		db.Close()
		return nil, err
	}
	if err := migrate(ctx, db); err != nil {
		db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func applyPragmas(ctx context.Context, db *sql.DB) error {
	pragmas := []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA synchronous=NORMAL;",
		"PRAGMA busy_timeout=5000;",
		"PRAGMA foreign_keys=ON;",
	}
	for _, p := range pragmas {
		if _, err := db.ExecContext(ctx, p); err != nil {
			return fmt.Errorf("apply pragma %q: %w", p, err)
		}
	}
	return nil
}

func migrate(ctx context.Context, db *sql.DB) error {
	const schema = `
CREATE TABLE IF NOT EXISTS request_logs (
	id TEXT PRIMARY KEY,
	timestamp TEXT NOT NULL,
	provider TEXT NOT NULL,
	model TEXT NOT NULL,
	endpoint TEXT NOT NULL,
	input_tokens INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	cache_creation_input_tokens INTEGER NOT NULL DEFAULT 0,
	cache_read_input_tokens INTEGER NOT NULL DEFAULT 0,
	request_duration_ms INTEGER NOT NULL DEFAULT 0,
	status_code INTEGER NOT NULL,
	is_streaming INTEGER NOT NULL DEFAULT 0,
	session_id TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	x_request_id TEXT NOT NULL DEFAULT '',
	request_fingerprint TEXT NOT NULL DEFAULT '',
	estimated_cost_usd REAL NOT NULL DEFAULT -1,
	error TEXT
);

CREATE INDEX IF NOT EXISTS idx_request_logs_timestamp ON request_logs(timestamp);
CREATE INDEX IF NOT EXISTS idx_request_logs_session ON request_logs(session_id, timestamp);
CREATE INDEX IF NOT EXISTS idx_request_logs_model ON request_logs(model, timestamp);
CREATE INDEX IF NOT EXISTS idx_request_logs_fingerprint ON request_logs(request_fingerprint, timestamp);
`
	if _, err := db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}
	if err := ensureNullableErrorColumn(ctx, db); err != nil {
		return err
	}
	return nil
}

func ensureNullableErrorColumn(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info(request_logs)")
	if err != nil {
		return fmt.Errorf("pragma table_info(request_logs): %w", err)
	}
	defer rows.Close()

	errorNotNull := 0
	for rows.Next() {
		var (
			cid       int
			name      string
			typ       string
			notNull   int
			defaultV  sql.NullString
			primaryID int
		)
		if err := rows.Scan(&cid, &name, &typ, &notNull, &defaultV, &primaryID); err != nil {
			return fmt.Errorf("scan table_info row: %w", err)
		}
		if name == "error" {
			errorNotNull = notNull
			break
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate table_info rows: %w", err)
	}
	if errorNotNull == 0 {
		return nil
	}

	const rebuild = `
CREATE TABLE request_logs_new (
	id TEXT PRIMARY KEY,
	timestamp TEXT NOT NULL,
	provider TEXT NOT NULL,
	model TEXT NOT NULL,
	endpoint TEXT NOT NULL,
	input_tokens INTEGER NOT NULL DEFAULT 0,
	output_tokens INTEGER NOT NULL DEFAULT 0,
	cache_creation_input_tokens INTEGER NOT NULL DEFAULT 0,
	cache_read_input_tokens INTEGER NOT NULL DEFAULT 0,
	request_duration_ms INTEGER NOT NULL DEFAULT 0,
	status_code INTEGER NOT NULL,
	is_streaming INTEGER NOT NULL DEFAULT 0,
	session_id TEXT NOT NULL,
	user_agent TEXT NOT NULL DEFAULT '',
	x_request_id TEXT NOT NULL DEFAULT '',
	request_fingerprint TEXT NOT NULL DEFAULT '',
	estimated_cost_usd REAL NOT NULL DEFAULT -1,
	error TEXT
);

INSERT INTO request_logs_new (
	id, timestamp, provider, model, endpoint,
	input_tokens, output_tokens, cache_creation_input_tokens, cache_read_input_tokens,
	request_duration_ms, status_code, is_streaming, session_id,
	user_agent, x_request_id, request_fingerprint, estimated_cost_usd, error
)
SELECT
	id, timestamp, provider, model, endpoint,
	input_tokens, output_tokens, cache_creation_input_tokens, cache_read_input_tokens,
	request_duration_ms, status_code, is_streaming, session_id,
	user_agent, x_request_id, request_fingerprint, estimated_cost_usd,
	NULLIF(error, '')
FROM request_logs;

DROP TABLE request_logs;
ALTER TABLE request_logs_new RENAME TO request_logs;

CREATE INDEX IF NOT EXISTS idx_request_logs_timestamp ON request_logs(timestamp);
CREATE INDEX IF NOT EXISTS idx_request_logs_session ON request_logs(session_id, timestamp);
CREATE INDEX IF NOT EXISTS idx_request_logs_model ON request_logs(model, timestamp);
CREATE INDEX IF NOT EXISTS idx_request_logs_fingerprint ON request_logs(request_fingerprint, timestamp);
`
	if _, err := db.ExecContext(ctx, rebuild); err != nil {
		return fmt.Errorf("rebuild request_logs with nullable error column: %w", err)
	}
	return nil
}
