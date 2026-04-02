package pricing

import "testing"

func TestEstimateAnthropicCost(t *testing.T) {
	cost, ok := EstimateCost(Usage{
		Provider:                 "anthropic",
		Model:                    "claude-sonnet-4-20250514",
		InputTokens:              1000000,
		OutputTokens:             1000000,
		CacheCreationInputTokens: 1000000,
		CacheReadInputTokens:     1000000,
	})
	if !ok {
		t.Fatal("expected known model")
	}
	// 3 + 15 + 3.75 + 0.30
	if diff(cost, 22.05) > 0.000001 {
		t.Fatalf("unexpected cost: %f", cost)
	}
}

func TestEstimateOpenAICost(t *testing.T) {
	cost, ok := EstimateCost(Usage{
		Provider:     "openai",
		Model:        "gpt-4o",
		InputTokens:  2000000,
		OutputTokens: 1000000,
	})
	if !ok {
		t.Fatal("expected known model")
	}
	if diff(cost, 25.0) > 0.000001 {
		t.Fatalf("unexpected cost: %f", cost)
	}
}

func TestAliasNormalization(t *testing.T) {
	cost, ok := EstimateCost(Usage{
		Provider:     "anthropic",
		Model:        "claude-sonnet-4-6",
		InputTokens:  1000000,
		OutputTokens: 0,
	})
	if !ok {
		t.Fatal("alias should resolve")
	}
	if diff(cost, 3.0) > 0.000001 {
		t.Fatalf("unexpected aliased cost: %f", cost)
	}
}

func TestUnknownModel(t *testing.T) {
	cost, ok := EstimateCost(Usage{Provider: "openai", Model: "unknown-model", InputTokens: 100})
	if ok {
		t.Fatal("expected unknown model")
	}
	if cost != -1 {
		t.Fatalf("expected -1 for unknown model, got %f", cost)
	}
}

func TestOpenAICachedInputDiscountApplied(t *testing.T) {
	cost, ok := EstimateCost(Usage{
		Provider:             "openai",
		Model:                "gpt-4o",
		InputTokens:          1_000_000,
		CacheReadInputTokens: 400_000,
		OutputTokens:         0,
	})
	if !ok {
		t.Fatal("expected known openai model")
	}
	// uncached: 600k*5 = 3.0; cached: 400k*2.5 = 1.0
	if diff(cost, 4.0) > 0.000001 {
		t.Fatalf("unexpected cached-input cost: %f", cost)
	}
}

func TestHaiku45FullModelIDPriced(t *testing.T) {
	cost, ok := EstimateCost(Usage{
		Provider:     "anthropic",
		Model:        "claude-haiku-4-5-20251001",
		InputTokens:  1_000_000,
		OutputTokens: 500_000,
	})
	if !ok {
		t.Fatal("expected full haiku 4.5 model id to be priced")
	}
	if diff(cost, 2.8) > 0.000001 {
		t.Fatalf("unexpected haiku 4.5 cost: %f", cost)
	}
}

func diff(a, b float64) float64 {
	if a > b {
		return a - b
	}
	return b - a
}
