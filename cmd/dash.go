package cmd

import (
	"context"
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/evgenybalyakin/tokmon/internal/dashboard"
	"github.com/evgenybalyakin/tokmon/internal/session"
	"github.com/evgenybalyakin/tokmon/internal/store"
	"github.com/spf13/cobra"
)

func newDashboardCommand() *cobra.Command {
	var sessionOverride string
	cmd := &cobra.Command{
		Use:     "dash",
		Aliases: []string{"dashboard"},
		Short:   "Open live terminal dashboard",
		RunE: func(_ *cobra.Command, _ []string) error {
			st, err := store.Open(dbPath)
			if err != nil {
				return err
			}
			defer st.Close()

			sid := sessionOverride
			if sid == "" {
				if active, err := readActiveSession(dbPath); err == nil && active != "" {
					sid = active
				}
				if sid == "" {
					if latest, err := st.LatestSessionID(context.Background()); err == nil && latest != "" {
						sid = latest
					}
				}
				if sid == "" {
					sid = session.Resolve(time.Now().UTC())
				}
			}

			m := dashboard.New(st, sid)
			p := tea.NewProgram(m, tea.WithAltScreen())
			if _, err := p.Run(); err != nil {
				if errors.Is(err, tea.ErrProgramKilled) {
					return nil
				}
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&sessionOverride, "session", "", "session id to display")
	return cmd
}
