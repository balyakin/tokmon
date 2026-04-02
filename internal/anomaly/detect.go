package anomaly

import (
	"sort"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/store"
)

type Severity string

const (
	SeverityInfo Severity = "info"
	SeverityWarn Severity = "warn"
	SeverityHigh Severity = "high"
)

type CacheBreak struct {
	Time            time.Time `json:"time"`
	Provider        string    `json:"provider"`
	Model           string    `json:"model"`
	Endpoint        string    `json:"endpoint"`
	CurrentCostUSD  float64   `json:"current_cost_usd"`
	MedianCostUSD   float64   `json:"median_cost_usd"`
	PreviousCacheAt time.Time `json:"previous_cache_at"`
	Severity        Severity  `json:"severity"`
}

type RetryLoop struct {
	StartTime        time.Time `json:"start_time"`
	Provider         string    `json:"provider"`
	Model            string    `json:"model"`
	Fingerprint      string    `json:"request_fingerprint"`
	Requests         int       `json:"requests"`
	WindowSeconds    int       `json:"window_seconds"`
	EstimatedWasteUS float64   `json:"estimated_waste_usd"`
	Has429Or5xx      bool      `json:"has_429_or_5xx"`
}

type TokenSpike struct {
	Time         time.Time `json:"time"`
	Provider     string    `json:"provider"`
	Model        string    `json:"model"`
	InputTokens  int64     `json:"input_tokens"`
	MedianTokens int64     `json:"median_tokens"`
	Ratio        float64   `json:"ratio"`
}

type Result struct {
	CacheBreaks []CacheBreak `json:"cache_breaks"`
	RetryLoops  []RetryLoop  `json:"retry_loops"`
	TokenSpikes []TokenSpike `json:"token_spikes"`
}

func Detect(rows []store.RequestLog) Result {
	if len(rows) == 0 {
		return Result{}
	}
	sorted := append([]store.RequestLog(nil), rows...)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Timestamp.Before(sorted[j].Timestamp)
	})

	return Result{
		CacheBreaks: detectCacheBreaks(sorted),
		RetryLoops:  detectRetryLoops(sorted),
		TokenSpikes: detectTokenSpikes(sorted),
	}
}

func detectCacheBreaks(rows []store.RequestLog) []CacheBreak {
	type state struct {
		lastCacheReadAt time.Time
		lastWasCached   bool
	}
	byKey := make(map[string]state)
	costByModel := make(map[string][]float64)
	out := make([]CacheBreak, 0)

	for _, r := range rows {
		key := r.Provider + "|" + r.Model + "|" + r.Endpoint
		st := byKey[key]
		if r.CacheReadInputTokens > 0 {
			st.lastCacheReadAt = r.Timestamp
			st.lastWasCached = true
			byKey[key] = st
		} else {
			if st.lastWasCached && !st.lastCacheReadAt.IsZero() && r.Timestamp.Sub(st.lastCacheReadAt) <= 15*time.Minute {
				median := medianFloat(costByModel[r.Model])
				sev := SeverityWarn
				if median > 0 && r.EstimatedCostUSD >= 2*median {
					sev = SeverityHigh
				}
				out = append(out, CacheBreak{
					Time:            r.Timestamp,
					Provider:        r.Provider,
					Model:           r.Model,
					Endpoint:        r.Endpoint,
					CurrentCostUSD:  maxFloat(r.EstimatedCostUSD, 0),
					MedianCostUSD:   median,
					PreviousCacheAt: st.lastCacheReadAt,
					Severity:        sev,
				})
			}
			st.lastWasCached = false
			byKey[key] = st
		}
		if r.EstimatedCostUSD >= 0 {
			costByModel[r.Model] = append(costByModel[r.Model], r.EstimatedCostUSD)
		}
	}
	return out
}

func detectRetryLoops(rows []store.RequestLog) []RetryLoop {
	byFingerprint := make(map[string][]store.RequestLog)
	for _, r := range rows {
		if r.RequestFingerprint == "" {
			continue
		}
		byFingerprint[r.RequestFingerprint] = append(byFingerprint[r.RequestFingerprint], r)
	}

	out := make([]RetryLoop, 0)
	for fp, items := range byFingerprint {
		sort.Slice(items, func(i, j int) bool {
			return items[i].Timestamp.Before(items[j].Timestamp)
		})

		i := 0
		for i < len(items) {
			j := i
			hasErr := false
			waste := 0.0
			for j < len(items) && items[j].Timestamp.Sub(items[i].Timestamp) <= 60*time.Second {
				if isRetryError(items[j]) {
					hasErr = true
				}
				if items[j].EstimatedCostUSD > 0 {
					waste += items[j].EstimatedCostUSD
				}
				j++
			}
			windowCount := j - i
			if windowCount >= 3 && hasErr {
				out = append(out, RetryLoop{
					StartTime:        items[i].Timestamp,
					Provider:         items[i].Provider,
					Model:            items[i].Model,
					Fingerprint:      fp,
					Requests:         windowCount,
					WindowSeconds:    int(items[j-1].Timestamp.Sub(items[i].Timestamp).Seconds()),
					EstimatedWasteUS: waste,
					Has429Or5xx:      hasErr,
				})
				i = j
				continue
			}
			i++
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].StartTime.Before(out[j].StartTime) })
	return out
}

func detectTokenSpikes(rows []store.RequestLog) []TokenSpike {
	inputsBySessionModel := make(map[string][]int64)
	out := make([]TokenSpike, 0)

	for _, r := range rows {
		key := r.SessionID + "|" + r.Model
		past := inputsBySessionModel[key]
		med := medianInt(past)
		if med > 0 && float64(r.InputTokens) > 3*float64(med) {
			out = append(out, TokenSpike{
				Time:         r.Timestamp,
				Provider:     r.Provider,
				Model:        r.Model,
				InputTokens:  r.InputTokens,
				MedianTokens: med,
				Ratio:        float64(r.InputTokens) / float64(med),
			})
		}
		inputsBySessionModel[key] = append(inputsBySessionModel[key], r.InputTokens)
	}

	return out
}

func isRetryError(r store.RequestLog) bool {
	if r.Error != "" {
		return true
	}
	if r.StatusCode == 429 {
		return true
	}
	return r.StatusCode >= 500
}

func medianFloat(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	dup := append([]float64(nil), values...)
	sort.Float64s(dup)
	mid := len(dup) / 2
	if len(dup)%2 == 0 {
		return (dup[mid-1] + dup[mid]) / 2
	}
	return dup[mid]
}

func medianInt(values []int64) int64 {
	if len(values) == 0 {
		return 0
	}
	dup := append([]int64(nil), values...)
	sort.Slice(dup, func(i, j int) bool { return dup[i] < dup[j] })
	mid := len(dup) / 2
	if len(dup)%2 == 0 {
		return (dup[mid-1] + dup[mid]) / 2
	}
	return dup[mid]
}

func maxFloat(v, floor float64) float64 {
	if v < floor {
		return floor
	}
	return v
}
