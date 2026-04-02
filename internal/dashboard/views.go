package dashboard

import (
	"fmt"
	"strings"
	"time"
)

func renderMainView(m Model) string {
	if m.err != nil {
		return styleErr.Render("tokmon dashboard error: " + m.err.Error())
	}

	b := &strings.Builder{}
	b.WriteString(styleTitle.Render("tokmon dashboard"))
	b.WriteString("\n")
	b.WriteString(styleSub.Render(fmt.Sprintf("Session: %s", m.sessionID)))
	b.WriteString("\n")

	sum := m.report.Summary
	cacheRate := 0.0
	if sum.InputTokens > 0 {
		cacheRate = (float64(sum.CacheReadInputTokens) / float64(sum.InputTokens)) * 100
	}

	totals := fmt.Sprintf(
		"Requests: %d  Input: %s  Output: %s  Cost: $%.4f  Errors: %d\nCache reads: %s (%.1f%%)  Cache writes: %s",
		sum.Requests,
		humanInt(sum.InputTokens),
		humanInt(sum.OutputTokens),
		sum.KnownCostUSD,
		sum.ErrorCount,
		humanInt(sum.CacheReadInputTokens),
		cacheRate,
		humanInt(sum.CacheCreationInputTokens),
	)
	if sum.UnknownCostRequestCount > 0 {
		totals += fmt.Sprintf("\nUnknown pricing: %d req (excluded from cost total)", sum.UnknownCostRequestCount)
	}
	b.WriteString(styleBox.Render(totals))
	b.WriteString("\n")

	b.WriteString(styleTitle.Render("Last 10 requests"))
	b.WriteString("\n")
	start := len(m.rows) - 10
	if start < 0 {
		start = 0
	}
	for i := len(m.rows) - 1; i >= start; i-- {
		r := m.rows[i]
		cachePct := 0.0
		if r.InputTokens > 0 {
			cachePct = (float64(r.CacheReadInputTokens) / float64(r.InputTokens)) * 100
		}
		line := fmt.Sprintf("%s %-20s in:%-8d out:%-7d cache:%5.1f%% cost:$%.4f status:%d",
			r.Timestamp.Format("15:04:05"),
			shortModel(r.Model),
			r.InputTokens,
			r.OutputTokens,
			cachePct,
			max0(r.EstimatedCostUSD),
			r.StatusCode,
		)
		if r.StatusCode >= 400 || r.Error != "" {
			b.WriteString(styleErr.Render(line))
		} else {
			b.WriteString(line)
		}
		b.WriteString("\n")
	}

	cacheBreaks := len(m.report.Anomalies.CacheBreaks)
	retryLoops := len(m.report.Anomalies.RetryLoops)
	spikes := len(m.report.Anomalies.TokenSpikes)
	cacheHealth := fmt.Sprintf("%s %.1f%% cache hit rate\n%d cache breaks detected in last hour", progressBar(cacheRate, 24), cacheRate, cacheBreaks)
	b.WriteString(styleBox.Render(cacheHealth))
	b.WriteString("\n")
	b.WriteString(styleBox.Render(fmt.Sprintf("Retry loops: %d  Token spikes: %d (last hour window)", retryLoops, spikes)))
	b.WriteString("\n")

	if m.message != "" {
		b.WriteString(styleSub.Render(m.message))
		b.WriteString("\n")
	}
	b.WriteString(styleSub.Render("q: quit   r: refresh   s: stats   e: export"))
	return b.String()
}

func renderStatsView(m Model) string {
	if m.err != nil {
		return styleErr.Render("tokmon stats view error: " + m.err.Error())
	}
	b := &strings.Builder{}
	b.WriteString(styleTitle.Render("tokmon stats"))
	b.WriteString("\n")
	b.WriteString(styleSub.Render(fmt.Sprintf("Session: %s", m.sessionID)))
	b.WriteString("\n\n")

	sum := m.report.Summary
	dur := "n/a"
	if sum.FirstTimestamp != nil && sum.LastTimestamp != nil {
		dur = sum.LastTimestamp.Sub(*sum.FirstTimestamp).Round(time.Second).String()
	}
	b.WriteString(fmt.Sprintf("Requests: %d\n", sum.Requests))
	b.WriteString(fmt.Sprintf("Duration: %s\n", dur))
	b.WriteString(fmt.Sprintf("Input: %s  Output: %s\n", humanInt(sum.InputTokens), humanInt(sum.OutputTokens)))
	b.WriteString(fmt.Sprintf("Cache read: %s  Cache write: %s\n", humanInt(sum.CacheReadInputTokens), humanInt(sum.CacheCreationInputTokens)))
	b.WriteString(fmt.Sprintf("Cost estimate: $%.4f\n", sum.KnownCostUSD))
	if sum.UnknownCostRequestCount > 0 {
		b.WriteString(styleWarn.Render(fmt.Sprintf("Unknown pricing: %d requests\n", sum.UnknownCostRequestCount)))
	}
	b.WriteString("\nBy model:\n")
	for i := range m.report.ByModel {
		bm := m.report.ByModel[i]
		b.WriteString(fmt.Sprintf("- %s: %d req, $%.4f (%.1f%%)\n", bm.Model, bm.Count, bm.CostUSD, bm.Share))
	}
	b.WriteString("\n")
	b.WriteString(styleSub.Render("Press s to return, q to quit"))
	return b.String()
}

func humanInt(v int64) string {
	if v >= 1_000_000 {
		return fmt.Sprintf("%.1fM", float64(v)/1_000_000)
	}
	if v >= 1_000 {
		return fmt.Sprintf("%.1fK", float64(v)/1_000)
	}
	return fmt.Sprintf("%d", v)
}

func shortModel(model string) string {
	if len(model) <= 20 {
		return model
	}
	return model[:20]
}

func max0(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}

func progressBar(percent float64, width int) string {
	if percent < 0 {
		percent = 0
	}
	if percent > 100 {
		percent = 100
	}
	filled := int((percent / 100.0) * float64(width))
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	return strings.Repeat("#", filled) + strings.Repeat("-", width-filled)
}
