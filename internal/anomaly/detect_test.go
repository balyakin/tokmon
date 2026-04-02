package anomaly

import (
	"testing"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/store"
)

func TestDetectCacheBreak(t *testing.T) {
	base := time.Now().UTC()
	rows := []store.RequestLog{
		{Timestamp: base, Provider: "anthropic", Model: "m1", Endpoint: "/v1/messages", CacheReadInputTokens: 1000, EstimatedCostUSD: 0.10},
		{Timestamp: base.Add(5 * time.Minute), Provider: "anthropic", Model: "m1", Endpoint: "/v1/messages", CacheReadInputTokens: 0, EstimatedCostUSD: 0.30},
	}
	r := Detect(rows)
	if len(r.CacheBreaks) != 1 {
		t.Fatalf("expected 1 cache break, got %d", len(r.CacheBreaks))
	}
	if r.CacheBreaks[0].Severity != SeverityHigh {
		t.Fatalf("expected high severity, got %s", r.CacheBreaks[0].Severity)
	}
}

func TestDetectRetryLoop(t *testing.T) {
	base := time.Now().UTC()
	rows := []store.RequestLog{
		{Timestamp: base, Provider: "anthropic", Model: "m1", RequestFingerprint: "fp", StatusCode: 429, EstimatedCostUSD: 0.1},
		{Timestamp: base.Add(10 * time.Second), Provider: "anthropic", Model: "m1", RequestFingerprint: "fp", StatusCode: 529, EstimatedCostUSD: 0.1},
		{Timestamp: base.Add(20 * time.Second), Provider: "anthropic", Model: "m1", RequestFingerprint: "fp", StatusCode: 200, EstimatedCostUSD: 0.1},
	}
	r := Detect(rows)
	if len(r.RetryLoops) != 1 {
		t.Fatalf("expected 1 retry loop, got %d", len(r.RetryLoops))
	}
	if r.RetryLoops[0].Requests != 3 {
		t.Fatalf("unexpected retry count: %+v", r.RetryLoops[0])
	}
}

func TestDetectTokenSpike(t *testing.T) {
	base := time.Now().UTC()
	rows := []store.RequestLog{
		{Timestamp: base, Provider: "openai", Model: "gpt-4o", InputTokens: 100},
		{Timestamp: base.Add(1 * time.Minute), Provider: "openai", Model: "gpt-4o", InputTokens: 120},
		{Timestamp: base.Add(2 * time.Minute), Provider: "openai", Model: "gpt-4o", InputTokens: 500},
	}
	r := Detect(rows)
	if len(r.TokenSpikes) != 1 {
		t.Fatalf("expected 1 token spike, got %d", len(r.TokenSpikes))
	}
	if r.TokenSpikes[0].MedianTokens != 110 {
		t.Fatalf("unexpected median: %+v", r.TokenSpikes[0])
	}
}

func TestNoFalsePositiveRetryLoopWithoutErrors(t *testing.T) {
	base := time.Now().UTC()
	rows := []store.RequestLog{
		{Timestamp: base, Provider: "anthropic", Model: "m1", RequestFingerprint: "fp", StatusCode: 200},
		{Timestamp: base.Add(10 * time.Second), Provider: "anthropic", Model: "m1", RequestFingerprint: "fp", StatusCode: 200},
		{Timestamp: base.Add(20 * time.Second), Provider: "anthropic", Model: "m1", RequestFingerprint: "fp", StatusCode: 200},
	}
	r := Detect(rows)
	if len(r.RetryLoops) != 0 {
		t.Fatalf("expected no retry loops, got %d", len(r.RetryLoops))
	}
}

func TestCacheBreakOnlyOnTransitionFromCacheToNoCache(t *testing.T) {
	base := time.Now().UTC()
	rows := []store.RequestLog{
		{Timestamp: base, Provider: "anthropic", Model: "m1", Endpoint: "/v1/messages", CacheReadInputTokens: 100},
		{Timestamp: base.Add(1 * time.Minute), Provider: "anthropic", Model: "m1", Endpoint: "/v1/messages", CacheReadInputTokens: 0},
		{Timestamp: base.Add(2 * time.Minute), Provider: "anthropic", Model: "m1", Endpoint: "/v1/messages", CacheReadInputTokens: 0},
	}

	r := Detect(rows)
	if len(r.CacheBreaks) != 1 {
		t.Fatalf("expected one cache-break transition, got %d", len(r.CacheBreaks))
	}
}

func TestTokenSpikeBaselineIsPerSession(t *testing.T) {
	base := time.Now().UTC()
	rows := []store.RequestLog{
		{Timestamp: base, SessionID: "s1", Provider: "openai", Model: "gpt-4o", InputTokens: 100},
		{Timestamp: base.Add(1 * time.Minute), SessionID: "s1", Provider: "openai", Model: "gpt-4o", InputTokens: 120},
		{Timestamp: base.Add(2 * time.Minute), SessionID: "s2", Provider: "openai", Model: "gpt-4o", InputTokens: 500},
	}
	r := Detect(rows)
	if len(r.TokenSpikes) != 0 {
		t.Fatalf("expected no spike across separate sessions, got %d", len(r.TokenSpikes))
	}
}
