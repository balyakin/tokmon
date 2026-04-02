package dashboard

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/evgenybalyakin/tokmon/internal/report"
	"github.com/evgenybalyakin/tokmon/internal/store"
)

const pollInterval = 500 * time.Millisecond

type Model struct {
	store     *store.Store
	sessionID string
	rows      []store.RequestLog
	report    report.StatsReport
	mode      string
	width     int
	height    int
	message   string
	err       error
}

type tickMsg struct{}
type loadedMsg struct {
	rows   []store.RequestLog
	report report.StatsReport
	err    error
}
type exportedMsg struct {
	path string
	err  error
}

func New(st *store.Store, sessionID string) Model {
	return Model{store: st, sessionID: sessionID, mode: "main"}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(loadCmd(m.store, m.sessionID), tickCmd())
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "r":
			m.message = "manual refresh"
			return m, loadCmd(m.store, m.sessionID)
		case "s":
			if m.mode == "main" {
				m.mode = "stats"
			} else {
				m.mode = "main"
			}
			return m, nil
		case "e":
			return m, exportCmd(m.store, m.sessionID)
		}
	case loadedMsg:
		m.rows = msg.rows
		m.err = msg.err
		m.report = msg.report
		if msg.err == nil {
			m.message = fmt.Sprintf("updated %s", time.Now().Format("15:04:05"))
		}
		return m, nil
	case tickMsg:
		return m, tea.Batch(loadCmd(m.store, m.sessionID), tickCmd())
	case exportedMsg:
		if msg.err != nil {
			m.message = "export failed: " + msg.err.Error()
		} else {
			m.message = "exported: " + msg.path
		}
		return m, nil
	}
	return m, nil
}

func (m Model) View() string {
	if m.mode == "stats" {
		return renderStatsView(m)
	}
	return renderMainView(m)
}

func tickCmd() tea.Cmd {
	return tea.Tick(pollInterval, func(time.Time) tea.Msg { return tickMsg{} })
}

func loadCmd(st *store.Store, sessionID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		filter := store.QueryFilter{
			SessionID: &sessionID,
		}

		summary, err := st.Summary(ctx, filter)
		if err != nil {
			return loadedMsg{err: err}
		}
		models, err := st.ModelSummary(ctx, filter)
		if err != nil {
			return loadedMsg{err: err}
		}

		recentRows, err := st.QueryRequests(ctx, store.QueryFilter{
			SessionID: &sessionID,
			Desc:      true,
			Limit:     20,
		})
		if err != nil {
			return loadedMsg{err: err}
		}
		reverseRows(recentRows)

		anomalyFilter := store.QueryFilter{SessionID: &sessionID, Desc: true, Limit: 2000}
		if summary.LastTimestamp != nil {
			from := summary.LastTimestamp.Add(-1 * time.Hour)
			anomalyFilter.From = &from
		}
		anomalyRows, err := st.QueryRequests(ctx, anomalyFilter)
		if err != nil {
			return loadedMsg{err: err}
		}
		reverseRows(anomalyRows)

		rep := report.BuildFromAggregates(summary, models, anomalyRows)
		return loadedMsg{rows: recentRows, report: rep, err: nil}
	}
}

func exportCmd(st *store.Store, sessionID string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rows, err := st.QueryRequests(ctx, store.QueryFilter{SessionID: &sessionID, Desc: false})
		if err != nil {
			return exportedMsg{err: err}
		}

		name := filepath.Join(".", fmt.Sprintf("tokmon-export-%s-%s.json", sessionID, time.Now().UTC().Format("20060102T150405.000000000")))
		payload, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return exportedMsg{err: err}
		}
		file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return exportedMsg{err: err}
		}
		if _, err := file.Write(payload); err != nil {
			_ = file.Close()
			return exportedMsg{err: err}
		}
		if err := file.Sync(); err != nil {
			_ = file.Close()
			return exportedMsg{err: err}
		}
		if err := file.Close(); err != nil {
			return exportedMsg{err: err}
		}
		return exportedMsg{path: name}
	}
}

func reverseRows(rows []store.RequestLog) {
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
}
