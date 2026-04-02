package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInsertAndQueryBySession(t *testing.T) {
	st := openTempStore(t)
	defer st.Close()

	ctx := context.Background()
	now := time.Now().UTC()

	rows := []RequestLog{
		{ID: "1", Timestamp: now, Provider: "anthropic", Model: "m1", Endpoint: "/v1/messages", StatusCode: 200, SessionID: "s1", RequestFingerprint: "fp1", EstimatedCostUSD: 0.1},
		{ID: "2", Timestamp: now.Add(time.Second), Provider: "anthropic", Model: "m2", Endpoint: "/v1/messages", StatusCode: 500, SessionID: "s2", RequestFingerprint: "fp2", EstimatedCostUSD: -1},
	}
	for _, r := range rows {
		if err := st.InsertRequest(ctx, r); err != nil {
			t.Fatalf("insert: %v", err)
		}
	}

	session := "s1"
	got, err := st.QueryRequests(ctx, QueryFilter{SessionID: &session})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 row, got %d", len(got))
	}
	if got[0].ID != "1" {
		t.Fatalf("unexpected row: %+v", got[0])
	}
}

func TestSummaryUnknownPricing(t *testing.T) {
	st := openTempStore(t)
	defer st.Close()
	ctx := context.Background()
	now := time.Now().UTC()

	if err := st.InsertRequest(ctx, RequestLog{ID: "1", Timestamp: now, Provider: "openai", Model: "x", Endpoint: "/v1/chat/completions", SessionID: "s", StatusCode: 200, EstimatedCostUSD: -1, InputTokens: 100}); err != nil {
		t.Fatalf("insert: %v", err)
	}
	if err := st.InsertRequest(ctx, RequestLog{ID: "2", Timestamp: now.Add(time.Second), Provider: "openai", Model: "gpt-4o", Endpoint: "/v1/chat/completions", SessionID: "s", StatusCode: 200, EstimatedCostUSD: 0.2, InputTokens: 200}); err != nil {
		t.Fatalf("insert: %v", err)
	}

	summary, err := st.Summary(ctx, QueryFilter{})
	if err != nil {
		t.Fatalf("summary: %v", err)
	}
	if summary.UnknownCostRequestCount != 1 {
		t.Fatalf("expected 1 unknown, got %+v", summary)
	}
	if summary.KnownCostUSD != 0.2 {
		t.Fatalf("expected known cost 0.2, got %f", summary.KnownCostUSD)
	}
}

func TestSchemaDoesNotStorePromptResponseBodies(t *testing.T) {
	st := openTempStore(t)
	defer st.Close()

	var schema string
	err := st.db.QueryRow("SELECT sql FROM sqlite_master WHERE type='table' AND name='request_logs'").Scan(&schema)
	if err != nil {
		t.Fatalf("query schema: %v", err)
	}
	l := strings.ToLower(schema)
	if strings.Contains(l, "prompt") || strings.Contains(l, "response") || strings.Contains(l, "request_body") || strings.Contains(l, "response_body") {
		t.Fatalf("privacy regression: schema contains body-like columns: %s", schema)
	}
}

func TestErrorColumnStoresNullWhenNoError(t *testing.T) {
	st := openTempStore(t)
	defer st.Close()

	ctx := context.Background()
	now := time.Now().UTC()
	if err := st.InsertRequest(ctx, RequestLog{
		ID:                 "row-no-error",
		Timestamp:          now,
		Provider:           "openai",
		Model:              "gpt-4o",
		Endpoint:           "/v1/chat/completions",
		StatusCode:         200,
		SessionID:          "s",
		RequestFingerprint: "fp",
		EstimatedCostUSD:   0.01,
	}); err != nil {
		t.Fatalf("insert: %v", err)
	}

	var errField sql.NullString
	if err := st.db.QueryRow("SELECT error FROM request_logs WHERE id = ?", "row-no-error").Scan(&errField); err != nil {
		t.Fatalf("query error column: %v", err)
	}
	if errField.Valid {
		t.Fatalf("expected NULL error column, got %q", errField.String)
	}
}

func openTempStore(t *testing.T) *Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "tokmon-test.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return st
}
