package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/report"
	"github.com/evgenybalyakin/tokmon/internal/store"
	"github.com/spf13/cobra"
)

func newStatsCommand() *cobra.Command {
	var scope scopeFlags
	var asJSON bool
	var assertBudget float64
	var assertErrorRate float64
	var assertNoRetryLoops bool

	cmd := &cobra.Command{
		Use:   "stats",
		Short: "Print usage and anomaly summary",
		RunE: func(c *cobra.Command, _ []string) error {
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

			now := time.Now().In(loc)
			filter := scope.ToFilter(now, loc)
			rows, err := st.QueryRequests(context.Background(), filter)
			if err != nil {
				return err
			}

			rep := report.Build(rows)
			rep.ScopeLabel = scope.Label(now)
			rep.SessionID = scope.Session

			failed := false
			rep.Assertions = map[string]report.AssertResult{}

			if c.Flags().Changed("assert-budget") {
				pass := rep.Summary.KnownCostUSD <= assertBudget
				reason := ""
				if !pass {
					reason = fmt.Sprintf("budget exceeded: %.4f > %.4f", rep.Summary.KnownCostUSD, assertBudget)
					failed = true
				}
				rep.Assertions["budget"] = report.AssertResult{Passed: pass, Reason: reason}
			}

			if c.Flags().Changed("assert-error-rate") {
				errRate := 0.0
				if rep.Summary.Requests > 0 {
					errRate = float64(rep.Summary.ErrorCount) / float64(rep.Summary.Requests) * 100
				}
				pass := errRate <= assertErrorRate
				reason := ""
				if !pass {
					reason = fmt.Sprintf("error rate exceeded: %.2f%% > %.2f%%", errRate, assertErrorRate)
					failed = true
				}
				rep.Assertions["error_rate"] = report.AssertResult{Passed: pass, Reason: reason}
			}

			if assertNoRetryLoops {
				pass := len(rep.Anomalies.RetryLoops) == 0
				reason := ""
				if !pass {
					reason = fmt.Sprintf("retry loops detected: %d", len(rep.Anomalies.RetryLoops))
					failed = true
				}
				rep.Assertions["no_retry_loops"] = report.AssertResult{Passed: pass, Reason: reason}
			}

			if asJSON {
				enc := json.NewEncoder(os.Stdout)
				enc.SetIndent("", "  ")
				if err := enc.Encode(rep); err != nil {
					return err
				}
			} else {
				printStatsReport(rep)
			}

			if failed {
				if !asJSON {
					for k, v := range rep.Assertions {
						if !v.Passed {
							fmt.Fprintf(os.Stdout, "ASSERT %s FAILED: %s\n", k, v.Reason)
						}
					}
				}
				return &ExitError{Code: 2, Message: "tokmon stats assertions failed"}
			}

			return nil
		},
	}

	cmd.Flags().StringVar(&scope.Session, "session", "", "filter by session id")
	cmd.Flags().BoolVar(&scope.Today, "today", false, "show current day stats (default)")
	cmd.Flags().BoolVar(&scope.Week, "week", false, "show current week stats")
	cmd.Flags().BoolVar(&scope.All, "all", false, "show stats for all data")
	cmd.Flags().BoolVar(&asJSON, "json", false, "emit JSON")
	cmd.Flags().Float64Var(&assertBudget, "assert-budget", 0, "fail with exit 2 if known estimated cost exceeds this amount")
	cmd.Flags().Float64Var(&assertErrorRate, "assert-error-rate", 0, "fail with exit 2 if error rate percent exceeds this")
	cmd.Flags().BoolVar(&assertNoRetryLoops, "assert-no-retry-loops", false, "fail with exit 2 if retry loop anomalies are detected")
	return cmd
}

func printStatsReport(rep report.StatsReport) {
	fmt.Printf("tokmon stats - %s\n\n", rep.ScopeLabel)
	fmt.Printf("Requests:     %d\n", rep.Summary.Requests)
	if rep.Summary.FirstTimestamp != nil && rep.Summary.LastTimestamp != nil {
		d := rep.Summary.LastTimestamp.Sub(*rep.Summary.FirstTimestamp).Round(time.Second)
		fmt.Printf("Duration:     %s (first to last request)\n\n", d)
	}

	cachePct := 0.0
	if rep.Summary.InputTokens > 0 {
		cachePct = float64(rep.Summary.CacheReadInputTokens) / float64(rep.Summary.InputTokens) * 100
	}

	fmt.Println("Tokens:")
	fmt.Printf("  Input:      %s  (cache read: %s = %.1f%%)\n", comma(rep.Summary.InputTokens), comma(rep.Summary.CacheReadInputTokens), cachePct)
	fmt.Printf("  Output:     %s\n", comma(rep.Summary.OutputTokens))
	fmt.Printf("  Cache write:%s\n\n", comma(rep.Summary.CacheCreationInputTokens))

	fmt.Printf("Cost estimate: $%.4f\n\n", rep.Summary.KnownCostUSD)

	if len(rep.ByModel) > 0 {
		fmt.Println("By model:")
		for i := range rep.ByModel {
			m := rep.ByModel[i]
			fmt.Printf("  %s: %d reqs, $%.4f (%.1f%%)\n", m.Model, m.Count, m.CostUSD, m.Share)
		}
		fmt.Println()
	}

	fmt.Printf("Cache breaks: %d\n", len(rep.Anomalies.CacheBreaks))
	for i := 0; i < len(rep.Anomalies.CacheBreaks) && i < 5; i++ {
		cb := rep.Anomalies.CacheBreaks[i]
		fmt.Printf("  %s - %s: cache dropped, request cost $%.4f\n", cb.Time.Local().Format("15:04:05"), cb.Model, cb.CurrentCostUSD)
	}
	fmt.Println()

	fmt.Println("Top 5 most expensive requests:")
	for i := range rep.TopExpensive {
		t := rep.TopExpensive[i]
		cachePct := 0.0
		if t.Input > 0 {
			cachePct = float64(t.CacheRead) / float64(t.Input) * 100
		}
		fmt.Printf("  %d. %s %s in:%d out:%d cache:%.0f%% $%.4f\n", i+1, t.Time.Local().Format("15:04:05"), t.Model, t.Input, t.Output, cachePct, t.CostUSD)
	}
	fmt.Println()

	fmt.Printf("Errors: %d\n", rep.Summary.ErrorCount)
	sort.Slice(rep.Errors, func(i, j int) bool { return rep.Errors[i].Timestamp.Before(rep.Errors[j].Timestamp) })
	for i := 0; i < len(rep.Errors) && i < 10; i++ {
		e := rep.Errors[i]
		msg := e.Error
		if msg == "" {
			msg = httpStatusText(e.StatusCode)
		}
		fmt.Printf("  %s %d %s (%s)\n", e.Timestamp.Local().Format("15:04:05"), e.StatusCode, msg, e.Model)
	}
	fmt.Println()

	fmt.Printf("Unknown pricing: %d requests, %s input tokens (excluded from cost total)\n\n", rep.Summary.UnknownCostRequestCount, comma(rep.Summary.UnknownCostInputTokenSum))

	fmt.Printf("Retry loops: %d\n", len(rep.Anomalies.RetryLoops))
	for i := 0; i < len(rep.Anomalies.RetryLoops) && i < 5; i++ {
		rl := rep.Anomalies.RetryLoops[i]
		fmt.Printf("  %s - %s: %d requests in %ds, estimated waste $%.4f\n", rl.StartTime.Local().Format("15:04:05"), rl.Model, rl.Requests, rl.WindowSeconds, rl.EstimatedWasteUS)
	}
}

func comma(v int64) string {
	s := fmt.Sprintf("%d", v)
	n := len(s)
	if n <= 3 {
		return s
	}
	neg := false
	if s[0] == '-' {
		neg = true
		s = s[1:]
		n--
	}
	out := make([]byte, 0, len(s)+(n-1)/3)
	for i := 0; i < len(s); i++ {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, s[i])
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func httpStatusText(code int) string {
	switch code {
	case 429:
		return "Too Many Requests"
	case 529:
		return "Overloaded"
	default:
		if code >= 500 {
			return "Server Error"
		}
		if code >= 400 {
			return "Client Error"
		}
		return ""
	}
}
