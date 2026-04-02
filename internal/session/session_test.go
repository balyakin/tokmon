package session

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestNormalizeSanitizesAndTruncates(t *testing.T) {
	in := strings.Repeat("a", 150) + " !@#"
	out := Normalize(in)
	if len(out) != 128 {
		t.Fatalf("expected length 128 after truncation, got %d", len(out))
	}
	if strings.ContainsAny(out, " !@#") {
		t.Fatalf("expected unsafe chars to be replaced, got %q", out)
	}
}

func TestNormalizeEmptyFallback(t *testing.T) {
	out := Normalize("   ")
	if !strings.HasPrefix(out, "session-") {
		t.Fatalf("expected session-* fallback, got %q", out)
	}
}

func TestResolveUsesEnvOverride(t *testing.T) {
	old := os.Getenv("TOKMON_SESSION")
	t.Cleanup(func() { _ = os.Setenv("TOKMON_SESSION", old) })
	_ = os.Setenv("TOKMON_SESSION", "custom session!*id")

	got := Resolve(time.Unix(123, 0))
	if got != "custom-session--id" {
		t.Fatalf("expected normalized env value, got %q", got)
	}
}

func TestResolveDefaultIncludesPidAndStart(t *testing.T) {
	old := os.Getenv("TOKMON_SESSION")
	t.Cleanup(func() { _ = os.Setenv("TOKMON_SESSION", old) })
	_ = os.Unsetenv("TOKMON_SESSION")

	start := time.Unix(1700000000, 0)
	got := Resolve(start)
	if !strings.Contains(got, "-"+strconv.Itoa(os.Getpid())+"-") {
		t.Fatalf("expected pid in session id, got %q", got)
	}
	if !strings.HasSuffix(got, "-1700000000") {
		t.Fatalf("expected process start unix suffix, got %q", got)
	}
}
