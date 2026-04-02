package budget

import (
	"bytes"
	"strings"
	"testing"
)

func TestWarnThresholds(t *testing.T) {
	var stderr bytes.Buffer
	c := NewChecker(Config{Enabled: true, Limit: 10, Scope: ScopeSession, Action: ActionWarn}, &stderr, strings.NewReader("\n"))

	res := c.Check(8.1, 0)
	if res.StopCode != 0 {
		t.Fatalf("unexpected stop code at 80%%: %d", res.StopCode)
	}
	if !strings.Contains(stderr.String(), "budget at") {
		t.Fatalf("expected 80%% warning, got %q", stderr.String())
	}

	stderr.Reset()
	res = c.Check(10.1, 0)
	if res.StopCode != 0 {
		t.Fatalf("unexpected stop code for warn action: %d", res.StopCode)
	}
	if !strings.Contains(stderr.String(), "budget exceeded") {
		t.Fatalf("expected exceeded warning, got %q", stderr.String())
	}
}

func TestStopAction(t *testing.T) {
	var stderr bytes.Buffer
	c := NewChecker(Config{Enabled: true, Limit: 1, Scope: ScopeSession, Action: ActionStop}, &stderr, strings.NewReader("\n"))
	res := c.Check(1.1, 0)
	if res.StopCode != 1 {
		t.Fatalf("expected stop code 1, got %d", res.StopCode)
	}
}

func TestPauseNonTTYFallsBackToStopCode2(t *testing.T) {
	var stderr bytes.Buffer
	c := NewChecker(Config{Enabled: true, Limit: 1, Scope: ScopeSession, Action: ActionPause}, &stderr, strings.NewReader("\n"))
	res := c.Check(1.1, 0)
	if res.StopCode != 2 {
		t.Fatalf("expected stop code 2 for non-tty pause, got %d", res.StopCode)
	}
}

func TestUnknownPricingWarningPrintedOncePerWindow(t *testing.T) {
	var stderr bytes.Buffer
	c := NewChecker(Config{Enabled: true, Limit: 10, Scope: ScopeSession, Action: ActionWarn}, &stderr, strings.NewReader("\n"))

	_ = c.Check(1, 1)
	first := stderr.String()
	if !strings.Contains(first, "unknown pricing") {
		t.Fatalf("expected unknown pricing warning, got %q", first)
	}

	stderr.Reset()
	_ = c.Check(2, 5)
	if strings.Contains(stderr.String(), "unknown pricing") {
		t.Fatalf("unknown pricing warning must not repeat in same window, got %q", stderr.String())
	}

	c.ResetWindow()
	stderr.Reset()
	_ = c.Check(3, 6)
	if !strings.Contains(stderr.String(), "unknown pricing") {
		t.Fatalf("expected unknown pricing warning after window reset, got %q", stderr.String())
	}
}
