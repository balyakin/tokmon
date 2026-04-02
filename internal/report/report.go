package report

import (
	"sort"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/anomaly"
	"github.com/evgenybalyakin/tokmon/internal/store"
)

type TopRequest struct {
	Time      time.Time `json:"time"`
	Model     string    `json:"model"`
	Input     int64     `json:"input_tokens"`
	Output    int64     `json:"output_tokens"`
	CacheRead int64     `json:"cache_read_input_tokens"`
	CostUSD   float64   `json:"cost_usd"`
}

type ModelBreakdown struct {
	Model   string  `json:"model"`
	Count   int64   `json:"count"`
	CostUSD float64 `json:"cost_usd"`
	Share   float64 `json:"share"`
}

type StatsReport struct {
	Summary       store.Summary           `json:"summary"`
	ByModel       []ModelBreakdown        `json:"by_model"`
	TopExpensive  []TopRequest            `json:"top_expensive"`
	Errors        []store.RequestLog      `json:"errors"`
	Anomalies     anomaly.Result          `json:"anomalies"`
	Rows          []store.RequestLog      `json:"rows,omitempty"`
	Assertions    map[string]AssertResult `json:"assertions,omitempty"`
	ScopeLabel    string                  `json:"scope_label"`
	SessionID     string                  `json:"session_id,omitempty"`
	GeneratedAt   time.Time               `json:"generated_at"`
	UnknownModels []string                `json:"unknown_models"`
}

type AssertResult struct {
	Passed bool   `json:"passed"`
	Reason string `json:"reason"`
}

func Build(rows []store.RequestLog) StatsReport {
	rep := StatsReport{
		GeneratedAt: time.Now().UTC(),
		Assertions:  map[string]AssertResult{},
	}

	byModelMap := map[string]*ModelBreakdown{}
	top := make([]store.RequestLog, 0, 5)

	for i := range rows {
		r := rows[i]
		rep.Summary.Requests++
		rep.Summary.InputTokens += r.InputTokens
		rep.Summary.OutputTokens += r.OutputTokens
		rep.Summary.CacheCreationInputTokens += r.CacheCreationInputTokens
		rep.Summary.CacheReadInputTokens += r.CacheReadInputTokens

		bm := byModelMap[r.Model]
		if bm == nil {
			bm = &ModelBreakdown{Model: r.Model}
			byModelMap[r.Model] = bm
		}
		bm.Count++

		if r.EstimatedCostUSD >= 0 {
			rep.Summary.KnownCostUSD += r.EstimatedCostUSD
			bm.CostUSD += r.EstimatedCostUSD
			insertTopCost(&top, r)
		} else {
			rep.Summary.UnknownCostRequestCount++
			rep.Summary.UnknownCostInputTokenSum += r.InputTokens
			rep.Summary.UnknownPricingPresent = true
			if len(rep.Summary.UnknownPricingModelSample) < 3 && !contains(rep.Summary.UnknownPricingModelSample, r.Model) {
				rep.Summary.UnknownPricingModelSample = append(rep.Summary.UnknownPricingModelSample, r.Model)
			}
			if len(rep.UnknownModels) < 6 && !contains(rep.UnknownModels, r.Model) {
				rep.UnknownModels = append(rep.UnknownModels, r.Model)
			}
		}
		if r.StatusCode >= 400 || r.Error != "" {
			rep.Summary.ErrorCount++
			rep.Errors = append(rep.Errors, r)
		}
		if rep.Summary.FirstTimestamp == nil || r.Timestamp.Before(*rep.Summary.FirstTimestamp) {
			t := r.Timestamp
			rep.Summary.FirstTimestamp = &t
		}
		if rep.Summary.LastTimestamp == nil || r.Timestamp.After(*rep.Summary.LastTimestamp) {
			t := r.Timestamp
			rep.Summary.LastTimestamp = &t
		}
	}

	for _, v := range byModelMap {
		if rep.Summary.KnownCostUSD > 0 {
			v.Share = (v.CostUSD / rep.Summary.KnownCostUSD) * 100
		}
		rep.ByModel = append(rep.ByModel, *v)
	}
	sort.Slice(rep.ByModel, func(i, j int) bool { return rep.ByModel[i].CostUSD > rep.ByModel[j].CostUSD })

	sort.Slice(top, func(i, j int) bool { return top[i].EstimatedCostUSD > top[j].EstimatedCostUSD })
	for i := 0; i < len(top); i++ {
		r := top[i]
		rep.TopExpensive = append(rep.TopExpensive, TopRequest{
			Time:      r.Timestamp,
			Model:     r.Model,
			Input:     r.InputTokens,
			Output:    r.OutputTokens,
			CacheRead: r.CacheReadInputTokens,
			CostUSD:   r.EstimatedCostUSD,
		})
	}

	rep.Anomalies = anomaly.Detect(rows)
	return rep
}

func BuildFromAggregates(summary store.Summary, models []store.ModelSummary, anomalyRows []store.RequestLog) StatsReport {
	rep := StatsReport{
		Summary:     summary,
		GeneratedAt: time.Now().UTC(),
	}
	if summary.UnknownCostRequestCount > 0 {
		rep.Summary.UnknownPricingPresent = true
	}
	for i := range models {
		m := models[i]
		item := ModelBreakdown{
			Model:   m.Model,
			Count:   m.Count,
			CostUSD: m.CostUSD,
		}
		if summary.KnownCostUSD > 0 {
			item.Share = (item.CostUSD / summary.KnownCostUSD) * 100
		}
		rep.ByModel = append(rep.ByModel, item)
	}
	sort.Slice(rep.ByModel, func(i, j int) bool { return rep.ByModel[i].CostUSD > rep.ByModel[j].CostUSD })
	rep.Anomalies = anomaly.Detect(anomalyRows)
	return rep
}

func insertTopCost(top *[]store.RequestLog, row store.RequestLog) {
	if len(*top) < 5 {
		*top = append(*top, row)
		sort.Slice(*top, func(i, j int) bool { return (*top)[i].EstimatedCostUSD > (*top)[j].EstimatedCostUSD })
		return
	}
	if row.EstimatedCostUSD <= (*top)[len(*top)-1].EstimatedCostUSD {
		return
	}
	(*top)[len(*top)-1] = row
	sort.Slice(*top, func(i, j int) bool { return (*top)[i].EstimatedCostUSD > (*top)[j].EstimatedCostUSD })
}

func contains(xs []string, item string) bool {
	for _, x := range xs {
		if x == item {
			return true
		}
	}
	return false
}
