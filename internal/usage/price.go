package usage

import (
	"regexp"
	"strings"
)

// price is the USD cost per million tokens of one model. Cache writes follow
// from the input price: 1.25x for the 5-minute cache, 2x for the 1-hour one.
type price struct {
	input, output, cacheRead float64
	fast                     bool // sold in fast mode, at twice every price
}

// prices are Anthropic's list prices, checked 2026-12-29:
// https://platform.claude.com/docs/en/about-claude/pricing
// A model that is missing here is reported as unpriced, never as free.
var prices = map[string]price{
	"claude-fable-5-2":  {8, 40, 0.20, true},
	"claude-mythos-5-2": {8, 40, 0.20, true},
	"claude-fable-5-1":  {10, 50, 0.25, false},
	"claude-mythos-5-1": {10, 50, 0.25, false},
	"claude-fable-5":    {10, 50, 1, false},
	"claude-opus-5-6":   {4, 20, 0.20, true},
	"claude-opus-5-5":   {4, 20, 0.20, true},
	"claude-opus-5":     {5, 25, 0.50, true},
	"claude-opus-4-8":   {5, 25, 0.50, false},
	"claude-opus-4-7":   {5, 25, 0.50, false},
	"claude-opus-4-6":   {5, 25, 0.50, false},
	"claude-opus-4-5":   {5, 25, 0.50, false},
	"claude-sonnet-5-6": {2, 10, 0.10, false},
	"claude-sonnet-5-5": {2, 10, 0.10, false},
	"claude-sonnet-5":   {2, 10, 0.20, false},
	"claude-sonnet-4-6": {3, 15, 0.30, false},
	"claude-sonnet-4-5": {3, 15, 0.30, false},
	"claude-haiku-5-5":  {0.10, 0.50, 0.01, false},
	"claude-haiku-4-5":  {1, 5, 0.10, false},
}

// longHaiku is the Claude Haiku 5.5 price once a prompt passes longPrompt tokens.
var longHaiku = price{0.50, 2.50, 0.05, false}

const longPrompt = 100_000

// modelSuffix is what an ID may carry after its name: a date, or a [1m] tag.
var modelSuffix = regexp.MustCompile(`(-\d{8})?(\[[^\]]*\])?$`)

// cost prices one reply. ok is false when the list price is unknown.
func cost(model, speed, geo string, t Tokens) (usd float64, ok bool) {
	name := modelSuffix.ReplaceAllString(strings.TrimSpace(model), "")
	p, ok := prices[name]
	if !ok || (speed == "fast" && !p.fast) {
		return 0, false
	}
	if name == "claude-haiku-5-5" && t.Input+t.CacheRead+t.CacheWrite5m+t.CacheWrite1h > longPrompt {
		p = longHaiku
	}
	usd = (float64(t.Input)*p.input +
		float64(t.Output)*p.output +
		float64(t.CacheRead)*p.cacheRead +
		float64(t.CacheWrite5m)*p.input*1.25 +
		float64(t.CacheWrite1h)*p.input*2) / 1_000_000
	if speed == "fast" {
		usd *= 2
	}
	if geo == "us" {
		usd *= 1.1
	}
	return usd, true
}
