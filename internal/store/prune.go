package store

import (
	"context"
	"fmt"
	"time"
)

func (s *Store) CountPrunable(ctx context.Context, olderThan time.Time, excludeSession string) (int64, error) {
	const q = `
SELECT COUNT(*)
FROM request_logs
WHERE timestamp < ?
  AND (? = '' OR session_id <> ?)`
	var c int64
	err := s.db.QueryRowContext(ctx, q, olderThan.UTC().Format(time.RFC3339Nano), excludeSession, excludeSession).Scan(&c)
	if err != nil {
		return 0, fmt.Errorf("count prunable rows: %w", err)
	}
	return c, nil
}

func (s *Store) CountPrunableForSession(ctx context.Context, olderThan time.Time, sessionID string) (int64, error) {
	const q = `
SELECT COUNT(*)
FROM request_logs
WHERE timestamp < ?
  AND session_id = ?`
	var c int64
	err := s.db.QueryRowContext(ctx, q, olderThan.UTC().Format(time.RFC3339Nano), sessionID).Scan(&c)
	if err != nil {
		return 0, fmt.Errorf("count prunable rows for session: %w", err)
	}
	return c, nil
}

func (s *Store) DeleteOlderThan(ctx context.Context, olderThan time.Time, excludeSession string) (int64, error) {
	const q = `
DELETE FROM request_logs
WHERE timestamp < ?
  AND (? = '' OR session_id <> ?)`
	res, err := s.db.ExecContext(ctx, q, olderThan.UTC().Format(time.RFC3339Nano), excludeSession, excludeSession)
	if err != nil {
		return 0, fmt.Errorf("delete old rows: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected: %w", err)
	}
	return n, nil
}

func (s *Store) DeleteOlderThanForSession(ctx context.Context, olderThan time.Time, sessionID string) (int64, error) {
	const q = `
DELETE FROM request_logs
WHERE timestamp < ?
  AND session_id = ?`
	res, err := s.db.ExecContext(ctx, q, olderThan.UTC().Format(time.RFC3339Nano), sessionID)
	if err != nil {
		return 0, fmt.Errorf("delete old rows for session: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("rows affected: %w", err)
	}
	return n, nil
}

func (s *Store) Vacuum(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, "VACUUM"); err != nil {
		return fmt.Errorf("vacuum: %w", err)
	}
	return nil
}
