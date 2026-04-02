package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseAnthropicJSON(t *testing.T) {
	body := mustFixture(t, "anthropic_response.json")
	u, err := ParseAnthropicJSON(body)
	if err != nil {
		t.Fatalf("ParseAnthropicJSON error: %v", err)
	}
	if u.Model != "claude-sonnet-4-20250514" {
		t.Fatalf("unexpected model: %s", u.Model)
	}
	if u.InputTokens != 12847 || u.OutputTokens != 2301 {
		t.Fatalf("unexpected usage: %+v", u)
	}
	if u.CacheReadInputTokens != 11200 {
		t.Fatalf("unexpected cache read: %+v", u)
	}
}

func TestParseAnthropicSSE(t *testing.T) {
	body := mustFixture(t, "anthropic_stream.txt")
	u, err := ParseAnthropicSSE(body)
	if err != nil {
		t.Fatalf("ParseAnthropicSSE error: %v", err)
	}
	if u.InputTokens != 12847 || u.OutputTokens != 2301 {
		t.Fatalf("unexpected usage: %+v", u)
	}
}

func TestParseAnthropicSSECached(t *testing.T) {
	body := mustFixture(t, "anthropic_stream_cached.txt")
	u, err := ParseAnthropicSSE(body)
	if err != nil {
		t.Fatalf("ParseAnthropicSSE cached error: %v", err)
	}
	if u.CacheReadInputTokens != 42000 {
		t.Fatalf("expected cache read 42000, got %+v", u)
	}
}

func TestParseOpenAIJSON(t *testing.T) {
	body := mustFixture(t, "openai_response.json")
	u, err := ParseOpenAIJSON(body)
	if err != nil {
		t.Fatalf("ParseOpenAIJSON error: %v", err)
	}
	if u.Model != "gpt-4o" {
		t.Fatalf("unexpected model: %s", u.Model)
	}
	if u.InputTokens != 1024 || u.OutputTokens != 256 {
		t.Fatalf("unexpected usage: %+v", u)
	}
	if u.CacheReadInputTokens != 128 {
		t.Fatalf("unexpected cached tokens: %+v", u)
	}
}

func TestParseOpenAISSE(t *testing.T) {
	body := mustFixture(t, "openai_stream.txt")
	u, err := ParseOpenAISSE(body)
	if err != nil {
		t.Fatalf("ParseOpenAISSE error: %v", err)
	}
	if u.InputTokens != 1024 || u.OutputTokens != 256 {
		t.Fatalf("unexpected usage: %+v", u)
	}
	if u.CacheReadInputTokens != 128 {
		t.Fatalf("unexpected cached tokens in stream: %+v", u)
	}
}

func TestParseAnthropicSSENoBlankLineBetweenEvents(t *testing.T) {
	body := strings.Join([]string{
		"event: message_start",
		"data: {\"type\":\"message_start\",\"message\":{\"model\":\"claude-sonnet-4-20250514\",\"usage\":{\"input_tokens\":321,\"cache_creation_input_tokens\":0,\"cache_read_input_tokens\":111}}}",
		"event: message_delta",
		"data: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":88}}",
		"event: message_stop",
		"data: {\"type\":\"message_stop\"}",
	}, "\n")

	u, err := ParseAnthropicSSE([]byte(body))
	if err != nil {
		t.Fatalf("ParseAnthropicSSE no-blank-line error: %v", err)
	}
	if u.InputTokens != 321 || u.OutputTokens != 88 || u.CacheReadInputTokens != 111 {
		t.Fatalf("unexpected usage for no-blank-line stream: %+v", u)
	}
}

func TestParseErrorBodies(t *testing.T) {
	if _, err := ParseAnthropicJSON([]byte(`{"type":"error","error":{"message":"bad"}}`)); err == nil {
		t.Fatal("expected anthropic parse error")
	}
	if _, err := ParseOpenAIJSON([]byte(`{"error":{"message":"bad"}}`)); err == nil {
		t.Fatal("expected openai parse error")
	}
}

func mustFixture(t *testing.T, name string) []byte {
	t.Helper()
	p := filepath.Join("..", "..", "testdata", name)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return b
}
