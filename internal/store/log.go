package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
)

func (s *Store) InsertRequest(ctx context.Context, r RequestLog) error {
	const q = `
INSERT INTO request_logs (
	id, timestamp, provider, model, endpoint,
	input_tokens, output_tokens, cache_creation_input_tokens, cache_read_input_tokens,
	request_duration_ms, status_code, is_streaming, session_id,
	user_agent, x_request_id, request_fingerprint, estimated_cost_usd, error
)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	errValue := any(nil)
	if r.Error != "" {
		errValue = r.Error
	}

	_, err := s.db.ExecContext(
		ctx,
		q,
		r.ID,
		r.Timestamp.UTC().Format(time.RFC3339Nano),
		r.Provider,
		r.Model,
		r.Endpoint,
		r.InputTokens,
		r.OutputTokens,
		r.CacheCreationInputTokens,
		r.CacheReadInputTokens,
		r.RequestDurationMS,
		r.StatusCode,
		boolToInt(r.IsStreaming),
		r.SessionID,
		r.UserAgent,
		r.XRequestID,
		r.RequestFingerprint,
		r.EstimatedCostUSD,
		errValue,
	)
	if err != nil {
		return fmt.Errorf("insert request log: %w", err)
	}
	return nil
}

func (s *Store) QueryRequests(ctx context.Context, filter QueryFilter) ([]RequestLog, error) {
	var sb strings.Builder
	sb.WriteString(`
SELECT
	id, timestamp, provider, model, endpoint,
	input_tokens, output_tokens, cache_creation_input_tokens, cache_read_input_tokens,
	request_duration_ms, status_code, is_streaming, session_id,
	user_agent, x_request_id, request_fingerprint, estimated_cost_usd, error
FROM request_logs`)

	whereClause, args := buildFilterWhere(filter)
	sb.WriteString(whereClause)
	if filter.Desc {
		sb.WriteString(" ORDER BY timestamp DESC")
	} else {
		sb.WriteString(" ORDER BY timestamp ASC")
	}
	if filter.Limit > 0 {
		sb.WriteString(" LIMIT ?")
		args = append(args, filter.Limit)
	}

	rows, err := s.db.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		return nil, fmt.Errorf("query request logs: %w", err)
	}
	defer rows.Close()

	out := make([]RequestLog, 0, 256)
	for rows.Next() {
		var (
			r        RequestLog
			ts       string
			iss      int
			errField sql.NullString
		)
		if err := rows.Scan(
			&r.ID,
			&ts,
			&r.Provider,
			&r.Model,
			&r.Endpoint,
			&r.InputTokens,
			&r.OutputTokens,
			&r.CacheCreationInputTokens,
			&r.CacheReadInputTokens,
			&r.RequestDurationMS,
			&r.StatusCode,
			&iss,
			&r.SessionID,
			&r.UserAgent,
			&r.XRequestID,
			&r.RequestFingerprint,
			&r.EstimatedCostUSD,
			&errField,
		); err != nil {
			return nil, fmt.Errorf("scan request log: %w", err)
		}
		parsed, err := time.Parse(time.RFC3339Nano, ts)
		if err != nil {
			return nil, fmt.Errorf("parse timestamp %q: %w", ts, err)
		}
		r.Timestamp = parsed
		r.IsStreaming = iss == 1
		if errField.Valid {
			r.Error = errField.String
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate request logs: %w", err)
	}
	return out, nil
}

func (s *Store) Summary(ctx context.Context, filter QueryFilter) (Summary, error) {
	whereClause, args := buildFilterWhere(filter)

	q := `
SELECT
	COUNT(*),
	COALESCE(SUM(input_tokens), 0),
	COALESCE(SUM(output_tokens), 0),
	COALESCE(SUM(cache_creation_input_tokens), 0),
	COALESCE(SUM(cache_read_input_tokens), 0),
	COALESCE(SUM(CASE WHEN estimated_cost_usd >= 0 THEN estimated_cost_usd ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN estimated_cost_usd < 0 THEN 1 ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN estimated_cost_usd < 0 THEN input_tokens ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN status_code >= 400 OR error IS NOT NULL THEN 1 ELSE 0 END), 0),
	MIN(timestamp),
	MAX(timestamp)
FROM request_logs` + whereClause

	var summary Summary
	var firstTS sql.NullString
	var lastTS sql.NullString
	if err := s.db.QueryRowContext(ctx, q, args...).Scan(
		&summary.Requests,
		&summary.InputTokens,
		&summary.OutputTokens,
		&summary.CacheCreationInputTokens,
		&summary.CacheReadInputTokens,
		&summary.KnownCostUSD,
		&summary.UnknownCostRequestCount,
		&summary.UnknownCostInputTokenSum,
		&summary.ErrorCount,
		&firstTS,
		&lastTS,
	); err != nil {
		return Summary{}, fmt.Errorf("summary query: %w", err)
	}

	if firstTS.Valid {
		parsed, err := time.Parse(time.RFC3339Nano, firstTS.String)
		if err != nil {
			return Summary{}, fmt.Errorf("parse first timestamp %q: %w", firstTS.String, err)
		}
		summary.FirstTimestamp = &parsed
	}
	if lastTS.Valid {
		parsed, err := time.Parse(time.RFC3339Nano, lastTS.String)
		if err != nil {
			return Summary{}, fmt.Errorf("parse last timestamp %q: %w", lastTS.String, err)
		}
		summary.LastTimestamp = &parsed
	}

	summary.UnknownPricingPresent = summary.UnknownCostRequestCount > 0
	if summary.UnknownPricingPresent {
		unknownQuery := `SELECT DISTINCT model FROM request_logs` + withExtraCondition(whereClause, "estimated_cost_usd < 0") + ` ORDER BY model LIMIT 3`
		rows, err := s.db.QueryContext(ctx, unknownQuery, args...)
		if err != nil {
			return Summary{}, fmt.Errorf("unknown pricing sample query: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var model string
			if err := rows.Scan(&model); err != nil {
				return Summary{}, fmt.Errorf("scan unknown pricing model: %w", err)
			}
			summary.UnknownPricingModelSample = append(summary.UnknownPricingModelSample, model)
		}
		if err := rows.Err(); err != nil {
			return Summary{}, fmt.Errorf("iterate unknown pricing model rows: %w", err)
		}
	}

	return summary, nil
}

func (s *Store) ModelSummary(ctx context.Context, filter QueryFilter) ([]ModelSummary, error) {
	whereClause, args := buildFilterWhere(filter)
	q := `
SELECT
	model,
	COUNT(*),
	COALESCE(SUM(CASE WHEN estimated_cost_usd >= 0 THEN estimated_cost_usd ELSE 0 END), 0)
FROM request_logs` + whereClause + `
GROUP BY model`

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("model summary query: %w", err)
	}
	defer rows.Close()

	out := make([]ModelSummary, 0, 16)
	for rows.Next() {
		var ms ModelSummary
		if err := rows.Scan(&ms.Model, &ms.Count, &ms.CostUSD); err != nil {
			return nil, fmt.Errorf("scan model summary row: %w", err)
		}
		out = append(out, ms)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate model summary rows: %w", err)
	}
	return out, nil
}

func (s *Store) CostForSession(ctx context.Context, sessionID string) (knownCost float64, unknownCount int64, err error) {
	const q = `
SELECT
	COALESCE(SUM(CASE WHEN estimated_cost_usd >= 0 THEN estimated_cost_usd ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN estimated_cost_usd < 0 THEN 1 ELSE 0 END), 0)
FROM request_logs
WHERE session_id = ?`
	if err := s.db.QueryRowContext(ctx, q, sessionID).Scan(&knownCost, &unknownCount); err != nil {
		return 0, 0, fmt.Errorf("session cost query: %w", err)
	}
	return knownCost, unknownCount, nil
}

func (s *Store) CostForDay(ctx context.Context, dayStart, dayEnd time.Time) (knownCost float64, unknownCount int64, err error) {
	const q = `
SELECT
	COALESCE(SUM(CASE WHEN estimated_cost_usd >= 0 THEN estimated_cost_usd ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN estimated_cost_usd < 0 THEN 1 ELSE 0 END), 0)
FROM request_logs
WHERE timestamp >= ? AND timestamp <= ?`
	if err := s.db.QueryRowContext(ctx, q, dayStart.UTC().Format(time.RFC3339Nano), dayEnd.UTC().Format(time.RFC3339Nano)).Scan(&knownCost, &unknownCount); err != nil {
		return 0, 0, fmt.Errorf("day cost query: %w", err)
	}
	return knownCost, unknownCount, nil
}

func (s *Store) LatestSessionID(ctx context.Context) (string, error) {
	const q = `
SELECT session_id
FROM request_logs
ORDER BY timestamp DESC
LIMIT 1`
	var sid string
	err := s.db.QueryRowContext(ctx, q).Scan(&sid)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("latest session query: %w", err)
	}
	return sid, nil
}

func buildFilterWhere(filter QueryFilter) (string, []any) {
	clauses := make([]string, 0, 3)
	args := make([]any, 0, 3)
	if filter.SessionID != nil {
		clauses = append(clauses, "session_id = ?")
		args = append(args, *filter.SessionID)
	}
	if filter.From != nil {
		clauses = append(clauses, "timestamp >= ?")
		args = append(args, filter.From.UTC().Format(time.RFC3339Nano))
	}
	if filter.To != nil {
		clauses = append(clauses, "timestamp <= ?")
		args = append(args, filter.To.UTC().Format(time.RFC3339Nano))
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func withExtraCondition(whereClause, extra string) string {
	if whereClause == "" {
		return " WHERE " + extra
	}
	return whereClause + " AND " + extra
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

type AsyncLogger struct {
	store  *Store
	queue  chan RequestLog
	warn   func(string)
	done   chan struct{}
	mu     sync.Mutex
	closed bool
}

func NewAsyncLogger(store *Store, queueSize int, warnFn func(string)) *AsyncLogger {
	if warnFn == nil {
		warnFn = func(string) {}
	}
	al := &AsyncLogger{
		store: store,
		queue: make(chan RequestLog, queueSize),
		warn:  warnFn,
		done:  make(chan struct{}),
	}
	go al.loop()
	return al
}

func (a *AsyncLogger) Enqueue(r RequestLog) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}

	select {
	case a.queue <- r:
		return
	default:
	}

	select {
	case <-a.queue:
		a.warn("telemetry queue full: dropping oldest row")
	default:
	}

	select {
	case a.queue <- r:
	default:
		a.warn("telemetry queue full: dropping current row")
	}
}

func (a *AsyncLogger) Shutdown(ctx context.Context) error {
	a.mu.Lock()
	if a.closed {
		a.mu.Unlock()
		return nil
	}
	a.closed = true
	close(a.queue)
	a.mu.Unlock()

	select {
	case <-a.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *AsyncLogger) loop() {
	defer close(a.done)
	for item := range a.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		err := a.store.InsertRequest(ctx, item)
		cancel()
		if err != nil {
			if errors.Is(err, sql.ErrConnDone) {
				a.warn("telemetry write failed: sqlite connection closed")
				return
			}
			a.warn("telemetry write failed: " + err.Error())
		}
	}
}
