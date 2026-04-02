package proxy

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/budget"
	"github.com/evgenybalyakin/tokmon/internal/store"
)

func TestDayScopeResetsBudgetWarningWindow(t *testing.T) {
	var stderr bytes.Buffer
	checker := budget.NewChecker(budget.Config{
		Enabled: true,
		Limit:   10,
		Scope:   budget.ScopeDay,
		Action:  budget.ActionWarn,
	}, &stderr, strings.NewReader("\n"))

	s := &Server{cfg: Config{Budget: checker, BudgetScope: budget.ScopeDay}}
	s.dayKey = "2026-04-01"

	day1 := time.Date(2026, 4, 1, 12, 0, 0, 0, time.Local)
	s.onRequestLogged(store.RequestLog{Timestamp: day1, EstimatedCostUSD: 8})
	if !strings.Contains(stderr.String(), "budget at") {
		t.Fatalf("expected 80%% warning on first day, got %q", stderr.String())
	}

	stderr.Reset()
	day2 := day1.Add(24 * time.Hour)
	s.onRequestLogged(store.RequestLog{Timestamp: day2, EstimatedCostUSD: 8})
	if !strings.Contains(stderr.String(), "budget at") {
		t.Fatalf("expected 80%% warning after day rollover reset, got %q", stderr.String())
	}
}

func TestWaitIfPausedBlocksUntilResume(t *testing.T) {
	s := &Server{}
	s.pauseMu.Lock()
	s.paused = true
	s.pauseCh = make(chan struct{})
	pauseCh := s.pauseCh
	s.pauseMu.Unlock()

	done := make(chan struct{})
	go func() {
		_ = s.waitIfPaused(context.Background())
		close(done)
	}()

	select {
	case <-done:
		t.Fatal("waitIfPaused returned while still paused")
	case <-time.After(50 * time.Millisecond):
	}

	s.pauseMu.Lock()
	s.paused = false
	close(pauseCh)
	s.pauseMu.Unlock()
	select {
	case <-done:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("waitIfPaused did not return after resume")
	}
}

func TestHandleProviderBlockedWhilePaused(t *testing.T) {
	s := &Server{cfg: Config{Stderr: io.Discard}}
	s.pauseMu.Lock()
	s.paused = true
	s.pauseCh = make(chan struct{})
	s.pauseMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", nil).WithContext(ctx)
	rr := httptest.NewRecorder()

	s.handleOpenAI(rr, req)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 while paused and context expires, got %d", rr.Code)
	}
}
