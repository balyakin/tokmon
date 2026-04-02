package proxy

import (
	"strings"
	"testing"
)

func TestRequestShapeStripsPromptText(t *testing.T) {
	body1 := []byte(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"user","content":"secret prompt one"}]}`)
	body2 := []byte(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"user","content":"totally different text"}]}`)

	shape1 := requestShape("POST", "/anthropic/v1/messages", body1, false)
	shape2 := requestShape("POST", "/anthropic/v1/messages", body2, false)

	if shape1 != shape2 {
		t.Fatalf("expected same shape for different prompt text\nshape1=%s\nshape2=%s", shape1, shape2)
	}
	if strings.Contains(shape1, "secret") || strings.Contains(shape1, "different") {
		t.Fatalf("shape leaked prompt text: %s", shape1)
	}
}

func TestRequestFingerprintSessionSalt(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","stream":true,"messages":[{"content":"hello"}]}`)
	fpA := requestFingerprint("session-a", "POST", "/openai/v1/chat/completions", body, false)
	fpB := requestFingerprint("session-b", "POST", "/openai/v1/chat/completions", body, false)

	if fpA == fpB {
		t.Fatalf("expected different fingerprints for different sessions")
	}
	if len(fpA) != 64 || len(fpB) != 64 {
		t.Fatalf("expected sha256 hex fingerprint lengths, got %d and %d", len(fpA), len(fpB))
	}
}

func TestEnsureOpenAIStreamUsagePatch(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"hi"}]}`)
	patched, changed := ensureOpenAIStreamUsage(body, true)
	if !changed {
		t.Fatal("expected patch to be applied")
	}
	if !strings.Contains(string(patched), "include_usage") {
		t.Fatalf("patched body must include stream_options.include_usage, got: %s", string(patched))
	}

	body2 := []byte(`{"model":"gpt-4o","stream":true,"stream_options":{"include_usage":false}}`)
	patched2, changed2 := ensureOpenAIStreamUsage(body2, true)
	if changed2 {
		t.Fatalf("expected no patch when include_usage already set, got: %s", string(patched2))
	}
}

func TestRequestShapeDistinguishesModelLiterals(t *testing.T) {
	bodyA := []byte(`{"model":"claude-opus-4-20250514","messages":[{"role":"user","content":"hi"}]}`)
	bodyB := []byte(`{"model":"claude-sonnet-4-20250514","messages":[{"role":"user","content":"hi"}]}`)

	shapeA := requestShape("POST", "/anthropic/v1/messages", bodyA, false)
	shapeB := requestShape("POST", "/anthropic/v1/messages", bodyB, false)
	if shapeA == shapeB {
		t.Fatalf("different models must produce different shapes\nA=%s\nB=%s", shapeA, shapeB)
	}
}

func TestRequestShapeDistinguishesStopSequence(t *testing.T) {
	bodyA := []byte(`{"model":"claude-sonnet-4-20250514","stop_sequence":"<END_A>","messages":[{"role":"user","content":"hi"}]}`)
	bodyB := []byte(`{"model":"claude-sonnet-4-20250514","stop_sequence":"<END_B>","messages":[{"role":"user","content":"hi"}]}`)

	shapeA := requestShape("POST", "/anthropic/v1/messages", bodyA, false)
	shapeB := requestShape("POST", "/anthropic/v1/messages", bodyB, false)
	if shapeA == shapeB {
		t.Fatalf("different stop_sequence values must produce different shapes\nA=%s\nB=%s", shapeA, shapeB)
	}
}

func TestExtractRequestMetadataFromTruncatedBody(t *testing.T) {
	body := []byte(`{"model":"gpt-4o","stream":true,"messages":[{"role":"user","content":"` + strings.Repeat("a", 1000))
	model, stream := extractRequestMetadata(body)
	if model != "gpt-4o" {
		t.Fatalf("expected model extracted from truncated body, got %q", model)
	}
	if !stream {
		t.Fatalf("expected stream=true from truncated body")
	}
}
