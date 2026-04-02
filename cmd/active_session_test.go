package cmd

import (
	"path/filepath"
	"testing"
)

func TestActiveSessionMarkerLifecycle(t *testing.T) {
	db := filepath.Join(t.TempDir(), "tokmon.db")

	if err := writeActiveSession(db, "session-1"); err != nil {
		t.Fatalf("write active session: %v", err)
	}

	got, err := readActiveSession(db)
	if err != nil {
		t.Fatalf("read active session: %v", err)
	}
	if got != "session-1" {
		t.Fatalf("unexpected active session marker: %q", got)
	}

	clearActiveSession(db, "another-session")
	got, err = readActiveSession(db)
	if err != nil {
		t.Fatalf("read active session after mismatch clear: %v", err)
	}
	if got != "session-1" {
		t.Fatalf("marker should remain after mismatch clear, got %q", got)
	}

	clearActiveSession(db, "session-1")
	got, err = readActiveSession(db)
	if err != nil {
		t.Fatalf("read active session after clear: %v", err)
	}
	if got != "" {
		t.Fatalf("marker should be removed, got %q", got)
	}
}
