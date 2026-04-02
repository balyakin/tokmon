package pricing

import "strings"

type ModelPricing struct {
	InputPerMillion      float64
	OutputPerMillion     float64
	CacheWritePerMillion float64
	CacheReadPerMillion  float64
}

type Usage struct {
	Provider                 string
	Model                    string
	InputTokens              int64
	OutputTokens             int64
	CacheCreationInputTokens int64
	CacheReadInputTokens     int64
}

var anthropicPricing = map[string]ModelPricing{
	"claude-sonnet-4-20250514": {
		InputPerMillion:      3.00,
		OutputPerMillion:     15.00,
		CacheWritePerMillion: 3.75,
		CacheReadPerMillion:  0.30,
	},
	"claude-opus-4-20250514": {
		InputPerMillion:      15.00,
		OutputPerMillion:     75.00,
		CacheWritePerMillion: 18.75,
		CacheReadPerMillion:  1.50,
	},
	"claude-haiku-4-5-20251001": {
		InputPerMillion:      0.80,
		OutputPerMillion:     4.00,
		CacheWritePerMillion: 1.00,
		CacheReadPerMillion:  0.08,
	},
	"claude-3-5-sonnet-20241022": {
		InputPerMillion:      3.00,
		OutputPerMillion:     15.00,
		CacheWritePerMillion: 3.75,
		CacheReadPerMillion:  0.30,
	},
	"claude-3-5-haiku-20241022": {
		InputPerMillion:      0.80,
		OutputPerMillion:     4.00,
		CacheWritePerMillion: 1.00,
		CacheReadPerMillion:  0.08,
	},
	"claude-3-opus-20240229": {
		InputPerMillion:      15.00,
		OutputPerMillion:     75.00,
		CacheWritePerMillion: 18.75,
		CacheReadPerMillion:  1.50,
	},
	"claude-3-sonnet-20240229": {
		InputPerMillion:      3.00,
		OutputPerMillion:     15.00,
		CacheWritePerMillion: 3.75,
		CacheReadPerMillion:  0.30,
	},
	"claude-3-haiku-20240307": {
		InputPerMillion:      0.25,
		OutputPerMillion:     1.25,
		CacheWritePerMillion: 0.30,
		CacheReadPerMillion:  0.03,
	},
}

var openAIPricing = map[string]ModelPricing{
	"gpt-4o": {
		InputPerMillion:     5.00,
		OutputPerMillion:    15.00,
		CacheReadPerMillion: 2.50,
	},
	"gpt-4o-mini": {
		InputPerMillion:     0.15,
		OutputPerMillion:    0.60,
		CacheReadPerMillion: 0.075,
	},
	"o3": {
		InputPerMillion:     10.00,
		OutputPerMillion:    40.00,
		CacheReadPerMillion: 5.00,
	},
	"o4-mini": {
		InputPerMillion:     1.10,
		OutputPerMillion:    4.40,
		CacheReadPerMillion: 0.55,
	},
}

var aliases = map[string]map[string]string{
	"anthropic": {
		"claude-sonnet-4-6":          "claude-sonnet-4-20250514",
		"claude-opus-4-6":            "claude-opus-4-20250514",
		"claude-haiku-4-5":           "claude-haiku-4-5-20251001",
		"claude-haiku-4-20250514":    "claude-haiku-4-5-20251001",
		"claude-3-5-sonnet-latest":   "claude-3-5-sonnet-20241022",
		"claude-3-5-haiku-latest":    "claude-3-5-haiku-20241022",
		"claude-3-opus-latest":       "claude-3-opus-20240229",
		"claude-3-sonnet-latest":     "claude-3-sonnet-20240229",
		"claude-3-haiku-latest":      "claude-3-haiku-20240307",
		"claude-haiku-4-5-20251001":  "claude-haiku-4-5-20251001",
		"claude-sonnet-4-20250514":   "claude-sonnet-4-20250514",
		"claude-opus-4-20250514":     "claude-opus-4-20250514",
		"claude-3-5-sonnet-20241022": "claude-3-5-sonnet-20241022",
		"claude-3-5-haiku-20241022":  "claude-3-5-haiku-20241022",
	},
	"openai": {
		"gpt-4o-latest": "gpt-4o",
	},
}

func NormalizeModel(provider, model string) string {
	p := strings.ToLower(strings.TrimSpace(provider))
	m := strings.TrimSpace(model)
	if m == "" {
		return m
	}
	if provAliases, ok := aliases[p]; ok {
		if normalized, ok := provAliases[m]; ok {
			return normalized
		}
	}
	return m
}

func EstimateCost(u Usage) (float64, bool) {
	provider := strings.ToLower(strings.TrimSpace(u.Provider))
	model := NormalizeModel(provider, u.Model)

	var p ModelPricing
	var ok bool
	switch provider {
	case "anthropic":
		p, ok = anthropicPricing[model]
	case "openai":
		p, ok = openAIPricing[model]
	default:
		ok = false
	}
	if !ok {
		return -1, false
	}

	cost := 0.0
	if provider == "openai" {
		cacheRead := u.CacheReadInputTokens
		if cacheRead < 0 {
			cacheRead = 0
		}
		if cacheRead > u.InputTokens {
			cacheRead = u.InputTokens
		}
		uncached := u.InputTokens - cacheRead
		cacheInputRate := p.CacheReadPerMillion
		if cacheInputRate <= 0 {
			cacheInputRate = p.InputPerMillion
		}
		cost += (float64(uncached) / 1_000_000.0) * p.InputPerMillion
		cost += (float64(cacheRead) / 1_000_000.0) * cacheInputRate
		cost += (float64(u.OutputTokens) / 1_000_000.0) * p.OutputPerMillion
		return cost, true
	}

	cost += (float64(u.InputTokens) / 1_000_000.0) * p.InputPerMillion
	cost += (float64(u.OutputTokens) / 1_000_000.0) * p.OutputPerMillion
	if provider == "anthropic" {
		cost += (float64(u.CacheCreationInputTokens) / 1_000_000.0) * p.CacheWritePerMillion
		cost += (float64(u.CacheReadInputTokens) / 1_000_000.0) * p.CacheReadPerMillion
	}
	return cost, true
}
