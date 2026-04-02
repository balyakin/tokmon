package store

import "time"

type RequestLog struct {
	ID                       string    `json:"id"`
	Timestamp                time.Time `json:"timestamp"`
	Provider                 string    `json:"provider"`
	Model                    string    `json:"model"`
	Endpoint                 string    `json:"endpoint"`
	InputTokens              int64     `json:"input_tokens"`
	OutputTokens             int64     `json:"output_tokens"`
	CacheCreationInputTokens int64     `json:"cache_creation_input_tokens"`
	CacheReadInputTokens     int64     `json:"cache_read_input_tokens"`
	RequestDurationMS        int64     `json:"request_duration_ms"`
	StatusCode               int       `json:"status_code"`
	IsStreaming              bool      `json:"is_streaming"`
	SessionID                string    `json:"session_id"`
	UserAgent                string    `json:"user_agent"`
	XRequestID               string    `json:"x_request_id"`
	RequestFingerprint       string    `json:"request_fingerprint"`
	EstimatedCostUSD         float64   `json:"estimated_cost_usd"`
	Error                    string    `json:"error"`
}

type QueryFilter struct {
	SessionID *string
	From      *time.Time
	To        *time.Time
	Limit     int
	Desc      bool
}

type Summary struct {
	Requests                  int64      `json:"requests"`
	InputTokens               int64      `json:"input_tokens"`
	OutputTokens              int64      `json:"output_tokens"`
	CacheCreationInputTokens  int64      `json:"cache_creation_input_tokens"`
	CacheReadInputTokens      int64      `json:"cache_read_input_tokens"`
	KnownCostUSD              float64    `json:"known_cost_usd"`
	UnknownCostRequestCount   int64      `json:"unknown_cost_request_count"`
	UnknownCostInputTokenSum  int64      `json:"unknown_cost_input_token_sum"`
	ErrorCount                int64      `json:"error_count"`
	FirstTimestamp            *time.Time `json:"first_timestamp,omitempty"`
	LastTimestamp             *time.Time `json:"last_timestamp,omitempty"`
	UnknownPricingPresent     bool       `json:"unknown_pricing_present"`
	UnknownPricingModelSample []string   `json:"unknown_pricing_model_sample,omitempty"`
}

type ModelSummary struct {
	Model   string  `json:"model"`
	Count   int64   `json:"count"`
	CostUSD float64 `json:"cost_usd"`
}
