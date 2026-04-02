package cmd

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const activeSessionFileName = "active_session"

func activeSessionFilePath(db string) string {
	return filepath.Join(filepath.Dir(db), activeSessionFileName)
}

func writeActiveSession(db, sessionID string) error {
	path := activeSessionFilePath(db)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sessionID+"\n"), 0o644)
}

func readActiveSession(db string) (string, error) {
	raw, err := os.ReadFile(activeSessionFilePath(db))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func clearActiveSession(db, expectedSessionID string) {
	current, err := readActiveSession(db)
	if err != nil {
		return
	}
	if current != expectedSessionID {
		return
	}
	_ = os.Remove(activeSessionFilePath(db))
}
