package cmd

import (
	"os"
	"path/filepath"
)

func defaultDBPath() string {
	if v := os.Getenv("TOKMON_DB"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "tokmon.db"
	}
	return filepath.Join(home, ".tokmon", "tokmon.db")
}
