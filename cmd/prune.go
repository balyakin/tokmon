package cmd

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/store"
	"github.com/spf13/cobra"
)

func newPruneCommand() *cobra.Command {
	var olderThanRaw string
	var sessionID string
	var vacuum bool
	var dryRun bool

	cmd := &cobra.Command{
		Use:   "prune",
		Short: "Delete old telemetry rows",
		RunE: func(_ *cobra.Command, _ []string) error {
			age, err := parseAge(olderThanRaw)
			if err != nil {
				return err
			}
			cutoff := time.Now().UTC().Add(-age)

			st, err := store.Open(dbPath)
			if err != nil {
				return err
			}
			defer st.Close()

			ctx := context.Background()
			excludedSession := ""
			if sessionID == "" {
				excludedSession, err = readActiveSession(dbPath)
				if err != nil {
					return err
				}
				if excludedSession == "" {
					excludedSession, err = st.LatestSessionID(ctx)
					if err != nil {
						return err
					}
				}
			}

			var count int64
			if sessionID != "" {
				count, err = st.CountPrunableForSession(ctx, cutoff, sessionID)
			} else {
				count, err = st.CountPrunable(ctx, cutoff, excludedSession)
			}
			if err != nil {
				return err
			}

			if dryRun {
				fmt.Printf("dry-run: %d rows would be deleted (older than %s)\n", count, olderThanRaw)
				return nil
			}

			var deleted int64
			if sessionID != "" {
				deleted, err = st.DeleteOlderThanForSession(ctx, cutoff, sessionID)
			} else {
				deleted, err = st.DeleteOlderThan(ctx, cutoff, excludedSession)
			}
			if err != nil {
				return err
			}

			fmt.Printf("deleted %d rows\n", deleted)
			if vacuum {
				if err := st.Vacuum(ctx); err != nil {
					return err
				}
				fmt.Println("vacuum complete")
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&olderThanRaw, "older-than", "30d", "delete rows older than this age (e.g. 30d, 168h)")
	cmd.Flags().StringVar(&sessionID, "session", "", "only prune rows from this session")
	cmd.Flags().BoolVar(&vacuum, "vacuum", false, "vacuum database after deleting")
	cmd.Flags().BoolVar(&dryRun, "dry-run", true, "show what would be deleted")
	return cmd
}

func parseAge(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, fmt.Errorf("invalid age: empty")
	}
	if strings.HasSuffix(raw, "d") {
		num := strings.TrimSuffix(raw, "d")
		days, err := strconv.Atoi(num)
		if err != nil || days <= 0 {
			return 0, fmt.Errorf("invalid day duration: %s", raw)
		}
		return time.Duration(days) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: %w", raw, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("duration must be > 0")
	}
	return d, nil
}
