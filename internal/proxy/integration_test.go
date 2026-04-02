package proxy

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/store"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestProxyLogsNonStreamingRequest(t *testing.T) {
	st := openStoreForProxyTest(t)
	defer st.Close()

	logger := store.NewAsyncLogger(st, 32, func(string) {})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = logger.Shutdown(ctx)
	}()

	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"id":"msg_1","model":"claude-sonnet-4-20250514","usage":{"input_tokens":123,"output_tokens":45,"cache_creation_input_tokens":0,"cache_read_input_tokens":100}}`
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewBufferString(body)),
			Request:    req,
		}, nil
	})}

	s := &Server{cfg: Config{SessionID: "test-session", Store: st, Logger: logger, Client: client, Stderr: io.Discard}, stopCh: make(chan int, 1)}

	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", bytes.NewBufferString(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"user","content":"hello"}]}`))
	req.Header.Set("content-type", "application/json")
	rr := httptest.NewRecorder()

	s.handleAnthropic(rr, req)
	if rr.Code != 200 {
		t.Fatalf("expected 200, got %d", rr.Code)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := logger.Shutdown(ctx); err != nil {
		t.Fatalf("logger shutdown: %v", err)
	}

	rows, err := st.QueryRequests(context.Background(), store.QueryFilter{})
	if err != nil {
		t.Fatalf("query logs: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 log row, got %d", len(rows))
	}
	if rows[0].InputTokens != 123 || rows[0].OutputTokens != 45 {
		t.Fatalf("unexpected token usage: %+v", rows[0])
	}
}

func TestProxyStreamsImmediatelyAndLogsUsage(t *testing.T) {
	st := openStoreForProxyTest(t)
	defer st.Close()

	logger := store.NewAsyncLogger(st, 32, func(string) {})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = logger.Shutdown(ctx)
	}()

	streamPayload := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"model\":\"claude-sonnet-4-20250514\",\"usage\":{\"input_tokens\":100,\"cache_creation_input_tokens\":0,\"cache_read_input_tokens\":50}}}\n\nevent: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":12}}\n\n"
	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       io.NopCloser(bytes.NewBufferString(streamPayload)),
			Request:    req,
		}, nil
	})}

	s := &Server{cfg: Config{SessionID: "test-session", Store: st, Logger: logger, Client: client, Stderr: io.Discard}, stopCh: make(chan int, 1)}

	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", bytes.NewBufferString(`{"model":"claude-sonnet-4-20250514","stream":true}`))
	req.Header.Set("content-type", "application/json")
	rr := httptest.NewRecorder()

	s.handleAnthropic(rr, req)
	if rr.Code != 200 {
		t.Fatalf("expected 200, got %d", rr.Code)
	}
	if rr.Body.String() != streamPayload {
		t.Fatalf("stream mismatch\nwant: %q\n got: %q", streamPayload, rr.Body.String())
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := logger.Shutdown(ctx); err != nil {
		t.Fatalf("logger shutdown: %v", err)
	}

	rows, err := st.QueryRequests(context.Background(), store.QueryFilter{})
	if err != nil {
		t.Fatalf("query logs: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 log row, got %d", len(rows))
	}
	if rows[0].InputTokens != 100 || rows[0].OutputTokens != 12 {
		t.Fatalf("unexpected streaming usage: %+v", rows[0])
	}
}

func TestProxyHandlesConnectionDropWithoutPanic(t *testing.T) {
	st := openStoreForProxyTest(t)
	defer st.Close()

	logger := store.NewAsyncLogger(st, 32, func(string) {})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = logger.Shutdown(ctx)
	}()

	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
			Body:       &dropReadCloser{payload: []byte("event: message_start\ndata: {\"type\":\"message_start\"}\n\n")},
			Request:    req,
		}, nil
	})}

	s := &Server{cfg: Config{SessionID: "test-session", Store: st, Logger: logger, Client: client, Stderr: io.Discard}, stopCh: make(chan int, 1)}
	req := httptest.NewRequest(http.MethodPost, "/anthropic/v1/messages", bytes.NewBufferString(`{"model":"claude-sonnet-4-20250514","stream":true}`))
	req.Header.Set("content-type", "application/json")
	rr := httptest.NewRecorder()

	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("handler panicked on connection drop: %v", r)
		}
	}()

	s.handleAnthropic(rr, req)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := logger.Shutdown(ctx); err != nil {
		t.Fatalf("logger shutdown: %v", err)
	}

	rows, err := st.QueryRequests(context.Background(), store.QueryFilter{})
	if err != nil {
		t.Fatalf("query logs: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 log row after dropped stream, got %d", len(rows))
	}
}

func TestProxyDoesNotPersistRawErrorBody(t *testing.T) {
	st := openStoreForProxyTest(t)
	defer st.Close()

	logger := store.NewAsyncLogger(st, 32, func(string) {})
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = logger.Shutdown(ctx)
	}()

	client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		body := `{"error":{"type":"invalid_request_error","message":"Prompt contains secret: top_secret_token"}}`
		return &http.Response{
			StatusCode: 400,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(bytes.NewBufferString(body)),
			Request:    req,
		}, nil
	})}

	s := &Server{cfg: Config{SessionID: "test-session", Store: st, Logger: logger, Client: client, Stderr: io.Discard}, stopCh: make(chan int, 1)}
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", bytes.NewBufferString(`{"model":"gpt-4o","messages":[{"role":"user","content":"x"}]}`))
	req.Header.Set("content-type", "application/json")
	rr := httptest.NewRecorder()

	s.handleOpenAI(rr, req)
	if rr.Code != 400 {
		t.Fatalf("expected 400, got %d", rr.Code)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := logger.Shutdown(ctx); err != nil {
		t.Fatalf("logger shutdown: %v", err)
	}

	rows, err := st.QueryRequests(context.Background(), store.QueryFilter{})
	if err != nil {
		t.Fatalf("query logs: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if strings.Contains(strings.ToLower(rows[0].Error), "secret") || strings.Contains(strings.ToLower(rows[0].Error), "prompt") {
		t.Fatalf("error field leaked response content: %q", rows[0].Error)
	}
	if rows[0].Error == "" {
		t.Fatalf("expected generic error status message to be stored")
	}
}

type dropReadCloser struct {
	payload []byte
	sent    bool
}

func (d *dropReadCloser) Read(p []byte) (int, error) {
	if d.sent {
		return 0, errors.New("connection dropped")
	}
	d.sent = true
	n := copy(p, d.payload)
	return n, nil
}

func (d *dropReadCloser) Close() error { return nil }

func openStoreForProxyTest(t *testing.T) *store.Store {
	t.Helper()
	path := filepath.Join(t.TempDir(), "proxy-integration.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return st
}
