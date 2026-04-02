package parser

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func ParseOpenAIJSON(body []byte) (Usage, error) {
	var payload struct {
		Model string `json:"model"`
		Usage struct {
			PromptTokens       int64 `json:"prompt_tokens"`
			CompletionTokens   int64 `json:"completion_tokens"`
			PromptTokenDetails struct {
				CachedTokens int64 `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return Usage{}, fmt.Errorf("parse openai json: %w", err)
	}
	if payload.Model == "" && payload.Usage.PromptTokens == 0 && payload.Usage.CompletionTokens == 0 {
		return Usage{}, errors.New("openai usage not found")
	}
	return Usage{
		Model:                payload.Model,
		InputTokens:          payload.Usage.PromptTokens,
		OutputTokens:         payload.Usage.CompletionTokens,
		CacheReadInputTokens: payload.Usage.PromptTokenDetails.CachedTokens,
	}, nil
}

func ParseOpenAISSE(stream []byte) (Usage, error) {
	var usage Usage
	var seen bool

	scanner := bufio.NewScanner(bytes.NewReader(stream))
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		var msg map[string]any
		if err := json.Unmarshal([]byte(data), &msg); err != nil {
			continue
		}
		if model, _ := msg["model"].(string); model != "" {
			usage.Model = model
		}
		usageObj, _ := msg["usage"].(map[string]any)
		if usageObj == nil {
			continue
		}
		usage.InputTokens = toInt64(usageObj["prompt_tokens"])
		usage.OutputTokens = toInt64(usageObj["completion_tokens"])
		if details, _ := usageObj["prompt_tokens_details"].(map[string]any); details != nil {
			usage.CacheReadInputTokens = toInt64(details["cached_tokens"])
		}
		seen = true
	}
	if err := scanner.Err(); err != nil {
		return Usage{}, fmt.Errorf("scan openai stream: %w", err)
	}
	if !seen {
		return Usage{}, errors.New("openai stream usage not found")
	}
	return usage, nil
}
