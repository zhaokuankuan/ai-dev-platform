package llm

import (
	"math"
	"testing"

	"ai-dev-platform/server/internal/model"
)

func TestModelPriceMatchingAndCostCalculation(t *testing.T) {
	prices := []model.ModelPrice{
		{ModelName: "codex", InputPerM: 1.5, OutputPerM: 10, CacheReadPerM: 0.15, CacheWrite5mPerM: 1.9, CacheWrite1hPerM: 3.0, Currency: "USD", USDToCNY: 7.25},
		{ModelName: "gpt-6.3-astra", InputPerM: 2.0, OutputPerM: 16.0, CacheReadPerM: 0.2, CacheWrite5mPerM: 2.5, CacheWrite1hPerM: 4.0, Currency: "USD", USDToCNY: 7.25},
		{ModelName: "claude-sonnet-4", InputPerM: 3.0, OutputPerM: 15.0, CacheReadPerM: 0.3, CacheWrite5mPerM: 3.75, CacheWrite1hPerM: 6.0, Currency: "USD", USDToCNY: 7.25},
		{ModelName: "claude-haiku-3-5", InputPerM: 0.8, OutputPerM: 4.0, CacheReadPerM: 0.08, CacheWrite5mPerM: 1.0, CacheWrite1hPerM: 1.6, Currency: "USD", USDToCNY: 7.25},
		{ModelName: "gemini-4-neon", InputPerM: 2.0, OutputPerM: 12.0, CacheReadPerM: 0.2, CacheWrite5mPerM: 2.5, CacheWrite1hPerM: 4.0, Currency: "USD", USDToCNY: 7.25},
		{ModelName: "deepseek-chat", InputPerM: 2.0, OutputPerM: 8.0, CacheReadPerM: 0.5, CacheWrite5mPerM: 2.0, CacheWrite1hPerM: 4.0, Currency: "CNY", USDToCNY: 7.25},
	}

	// 1. Provider prefix + date suffix normalization
	p, ok := MatchPriceInList(prices, "anthropic/claude-sonnet-4-6-20251001")
	if !ok || p.ModelName != "claude-sonnet-4" {
		t.Fatalf("expected claude-sonnet-4, got ok=%v price=%+v", ok, p)
	}

	// 2. Effort suffix stripping
	p, ok = MatchPriceInList(prices, "gemini-4-neon-xhigh")
	if !ok || p.ModelName != "gemini-4-neon" {
		t.Fatalf("expected gemini-4-neon, got ok=%v price=%+v", ok, p)
	}

	// 3. Family fallback for claude-haiku-4-5 when only claude-haiku-3-5 is present
	p, ok = MatchPriceInList(prices, "claude-haiku-4-5")
	if !ok || p.ModelName != "claude-haiku-3-5" {
		t.Fatalf("expected claude-haiku-3-5 family fallback, got ok=%v price=%+v", ok, p)
	}

	// 4. Deterministic longest match (gpt-6.3-astra beats shorter codex)
	p, ok = MatchPriceInList(prices, "openai/gpt-6.3-astra-codex")
	if !ok || p.ModelName != "gpt-6.3-astra" {
		t.Fatalf("expected longest match gpt-6.3-astra, got ok=%v price=%+v", ok, p)
	}

	// 5. Exact 4-class cost + cache savings calculation (CNY direct)
	ds, _ := MatchPriceInList(prices, "deepseek-chat")
	u := Usage{
		InputTokens:  100_000, // 0.1M * 2 = 0.20 CNY
		OutputTokens: 50_000,  // 0.05M * 8 = 0.40 CNY
		CacheRead:    400_000, // 0.4M * 0.5 = 0.20 CNY
		CacheWrite5m: 100_000, // 0.1M * 2 = 0.20 CNY
		CacheWrite1h: 50_000,  // 0.05M * 4 = 0.20 CNY
	}
	cost := ComputeCostFromPrice(ds, u)
	if math.Abs(cost-1.2) > 1e-6 {
		t.Fatalf("expected 1.20 CNY, got %.6f", cost)
	}
	saved := ComputeCacheSavedFromPrice(ds, u.CacheRead)
	// 0.4M * (2.0 - 0.5) = 0.60 CNY saved
	if math.Abs(saved-0.6) > 1e-6 {
		t.Fatalf("expected 0.60 CNY cache savings, got %.6f", saved)
	}

	// 6. USD -> CNY conversion precision for tiny flash requests
	gem, _ := MatchPriceInList(prices, "gemini-4-neon")
	tinyCost := ComputeCostFromPrice(gem, Usage{InputTokens: 100, OutputTokens: 50})
	// (100*2 + 50*12)/1e6 * 7.25 = 800/1e6 * 7.25 = 0.0058 CNY
	if math.Abs(tinyCost-0.0058) > 1e-6 {
		t.Fatalf("expected 0.0058 CNY, got %.6f", tinyCost)
	}
}
