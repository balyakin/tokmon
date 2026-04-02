package cmd

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strconv"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/anomaly"
	"github.com/evgenybalyakin/tokmon/internal/store"
	"github.com/spf13/cobra"
)

func newExportCommand() *cobra.Command {
	var scope scopeFlags
	var format string
	var outputPath string
	var anomaliesOnly bool

	cmd := &cobra.Command{
		Use:   "export",
		Short: "Export telemetry data",
		RunE: func(_ *cobra.Command, _ []string) error {
			if err := scope.Validate(); err != nil {
				return err
			}
			loc, err := loadTimezone()
			if err != nil {
				return err
			}

			st, err := store.Open(dbPath)
			if err != nil {
				return err
			}
			defer st.Close()

			rows, err := st.QueryRequests(context.Background(), scope.ToFilter(nowIn(loc), loc))
			if err != nil {
				return err
			}

			w, closeFn, err := outputWriter(outputPath)
			if err != nil {
				return err
			}
			defer closeFn()

			switch format {
			case "json":
				if anomaliesOnly {
					enc := json.NewEncoder(w)
					enc.SetIndent("", "  ")
					return enc.Encode(anomaly.Detect(rows))
				}
				enc := json.NewEncoder(w)
				enc.SetIndent("", "  ")
				return enc.Encode(rows)
			case "jsonl":
				if anomaliesOnly {
					return writeAnomalyJSONL(w, anomaly.Detect(rows))
				}
				return writeRowsJSONL(w, rows)
			case "csv":
				if anomaliesOnly {
					return writeAnomalyCSV(w, anomaly.Detect(rows))
				}
				return writeRowsCSV(w, rows)
			default:
				return fmt.Errorf("unsupported format: %s", format)
			}
		},
	}

	cmd.Flags().StringVar(&scope.Session, "session", "", "filter by session id")
	cmd.Flags().BoolVar(&scope.Today, "today", false, "export current day stats (default)")
	cmd.Flags().BoolVar(&scope.Week, "week", false, "export current week stats")
	cmd.Flags().BoolVar(&scope.All, "all", false, "export all rows")
	cmd.Flags().StringVar(&format, "format", "json", "export format: json|csv|jsonl")
	cmd.Flags().StringVar(&outputPath, "output", "", "output file path (default stdout)")
	cmd.Flags().BoolVar(&anomaliesOnly, "anomalies-only", false, "export only anomaly events")
	return cmd
}

func outputWriter(path string) (io.Writer, func() error, error) {
	if path == "" {
		return os.Stdout, func() error { return nil }, nil
	}
	f, err := os.Create(path)
	if err != nil {
		return nil, nil, err
	}
	return f, f.Close, nil
}

func writeRowsJSONL(w io.Writer, rows []store.RequestLog) error {
	enc := json.NewEncoder(w)
	for i := range rows {
		if err := enc.Encode(rows[i]); err != nil {
			return err
		}
	}
	return nil
}

func writeRowsCSV(w io.Writer, rows []store.RequestLog) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{
		"id", "timestamp", "provider", "model", "endpoint",
		"input_tokens", "output_tokens", "cache_creation_input_tokens", "cache_read_input_tokens",
		"request_duration_ms", "status_code", "is_streaming", "session_id",
		"user_agent", "x_request_id", "request_fingerprint", "estimated_cost_usd", "error",
	}); err != nil {
		return err
	}
	for i := range rows {
		r := rows[i]
		rec := []string{
			r.ID,
			r.Timestamp.UTC().Format(time.RFC3339Nano),
			r.Provider,
			r.Model,
			r.Endpoint,
			strconv.FormatInt(r.InputTokens, 10),
			strconv.FormatInt(r.OutputTokens, 10),
			strconv.FormatInt(r.CacheCreationInputTokens, 10),
			strconv.FormatInt(r.CacheReadInputTokens, 10),
			strconv.FormatInt(r.RequestDurationMS, 10),
			strconv.Itoa(r.StatusCode),
			strconv.FormatBool(r.IsStreaming),
			r.SessionID,
			r.UserAgent,
			r.XRequestID,
			r.RequestFingerprint,
			fmt.Sprintf("%.8f", r.EstimatedCostUSD),
			r.Error,
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func writeAnomalyJSONL(w io.Writer, res anomaly.Result) error {
	enc := json.NewEncoder(w)
	for i := range res.CacheBreaks {
		if err := enc.Encode(map[string]any{"type": "cache_break", "event": res.CacheBreaks[i]}); err != nil {
			return err
		}
	}
	for i := range res.RetryLoops {
		if err := enc.Encode(map[string]any{"type": "retry_loop", "event": res.RetryLoops[i]}); err != nil {
			return err
		}
	}
	for i := range res.TokenSpikes {
		if err := enc.Encode(map[string]any{"type": "token_spike", "event": res.TokenSpikes[i]}); err != nil {
			return err
		}
	}
	return nil
}

func writeAnomalyCSV(w io.Writer, res anomaly.Result) error {
	cw := csv.NewWriter(w)
	if err := cw.Write([]string{"type", "time", "provider", "model", "endpoint", "details"}); err != nil {
		return err
	}
	for _, cb := range res.CacheBreaks {
		details := fmt.Sprintf("severity=%s cost=%.4f median=%.4f", cb.Severity, cb.CurrentCostUSD, cb.MedianCostUSD)
		if err := cw.Write([]string{"cache_break", cb.Time.UTC().Format(time.RFC3339Nano), cb.Provider, cb.Model, cb.Endpoint, details}); err != nil {
			return err
		}
	}
	for _, rl := range res.RetryLoops {
		details := fmt.Sprintf("requests=%d window=%ds waste=%.4f", rl.Requests, rl.WindowSeconds, rl.EstimatedWasteUS)
		if err := cw.Write([]string{"retry_loop", rl.StartTime.UTC().Format(time.RFC3339Nano), rl.Provider, rl.Model, "", details}); err != nil {
			return err
		}
	}
	for _, sp := range res.TokenSpikes {
		details := fmt.Sprintf("input=%d median=%d ratio=%.2f", sp.InputTokens, sp.MedianTokens, sp.Ratio)
		if err := cw.Write([]string{"token_spike", sp.Time.UTC().Format(time.RFC3339Nano), sp.Provider, sp.Model, "", details}); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

func nowIn(loc *time.Location) time.Time {
	return time.Now().In(loc)
}
