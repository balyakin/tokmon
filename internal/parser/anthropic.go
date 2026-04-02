package parser

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

func ParseAnthropicJSON(body []byte) (Usage, error) {
	var payload struct {
		Model string `json:"model"`
		Usage struct {
			InputTokens              int64 `json:"input_tokens"`
			OutputTokens             int64 `json:"output_tokens"`
			CacheCreationInputTokens int64 `json:"cache_creation_input_tokens"`
			CacheReadInputTokens     int64 `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return Usage{}, fmt.Errorf("parse anthropic json: %w", err)
	}
	if payload.Model == "" && payload.Usage.InputTokens == 0 && payload.Usage.OutputTokens == 0 {
		return Usage{}, errors.New("anthropic usage not found")
	}
	return Usage{
		Model:                    payload.Model,
		InputTokens:              payload.Usage.InputTokens,
		OutputTokens:             payload.Usage.OutputTokens,
		CacheCreationInputTokens: payload.Usage.CacheCreationInputTokens,
		CacheReadInputTokens:     payload.Usage.CacheReadInputTokens,
	}, nil
}

func ParseAnthropicSSE(stream []byte) (Usage, error) {
	// Anthropic streaming usage is split between message_start and message_delta.
	var (
		currentEvent string
		dataLines    []string
		usage        Usage
		seen         bool
	)

	scanner := bufio.NewScanner(bytes.NewReader(stream))
	scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)

	flush := func() error {
		if len(dataLines) == 0 {
			return nil
		}
		raw := strings.Join(dataLines, "\n")
		dataLines = dataLines[:0]

		var msg map[string]any
		if err := json.Unmarshal([]byte(raw), &msg); err != nil {
			return nil
		}

		typ, _ := msg["type"].(string)
		if typ == "message_start" || currentEvent == "message_start" {
			model, input, cacheCreate, cacheRead := parseAnthropicStart(msg)
			if model != "" {
				usage.Model = model
			}
			if input > 0 || cacheCreate > 0 || cacheRead > 0 {
				usage.InputTokens = input
				usage.CacheCreationInputTokens = cacheCreate
				usage.CacheReadInputTokens = cacheRead
				seen = true
			}
		}

		if typ == "message_delta" || currentEvent == "message_delta" {
			if out := parseAnthropicDelta(msg); out > 0 {
				usage.OutputTokens = out
				seen = true
			}
		}
		return nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := flush(); err != nil {
				return Usage{}, err
			}
			currentEvent = ""
			continue
		}
		if strings.HasPrefix(line, "event:") {
			if err := flush(); err != nil {
				return Usage{}, err
			}
			currentEvent = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			continue
		}
		if strings.HasPrefix(line, "data:") {
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" || data == "[DONE]" {
				continue
			}
			dataLines = append(dataLines, data)
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
	}
	if err := scanner.Err(); err != nil {
		return Usage{}, fmt.Errorf("scan anthropic stream: %w", err)
	}
	if err := flush(); err != nil {
		return Usage{}, err
	}

	if !seen {
		return Usage{}, errors.New("anthropic stream usage not found")
	}
	return usage, nil
}

func parseAnthropicStart(msg map[string]any) (model string, input, cacheCreate, cacheRead int64) {
	message, _ := msg["message"].(map[string]any)
	if message == nil {
		return "", 0, 0, 0
	}
	model, _ = message["model"].(string)
	usage, _ := message["usage"].(map[string]any)
	if usage == nil {
		return model, 0, 0, 0
	}
	input = toInt64(usage["input_tokens"])
	cacheCreate = toInt64(usage["cache_creation_input_tokens"])
	cacheRead = toInt64(usage["cache_read_input_tokens"])
	return model, input, cacheCreate, cacheRead
}

func parseAnthropicDelta(msg map[string]any) int64 {
	usage, _ := msg["usage"].(map[string]any)
	if usage == nil {
		return 0
	}
	return toInt64(usage["output_tokens"])
}

func toInt64(v any) int64 {
	switch t := v.(type) {
	case float64:
		return int64(t)
	case int64:
		return t
	case int:
		return int64(t)
	case json.Number:
		i, _ := t.Int64()
		return i
	default:
		return 0
	}
}
