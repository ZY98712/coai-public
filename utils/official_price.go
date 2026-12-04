package utils

import "strings"

// officialTokenPrices: the vendor's price in US dollars per 1M tokens
// (input, output). The margin report divides a model's current site price by
// it to know how many points the site charges per official dollar for that
// model; a model not listed is assumed to be charged UpstreamPointsPerUSD.
// Sources: OpenAI pricing page (read 2026-11-17), Anthropic pricing
// (2026-11-03).
var officialTokenPrices = map[string][2]float64{
	"gpt-6-luna":        {0.10, 0.50},
	"gpt-6.2-sol":       {2, 10},
	"gpt-6.2-astra":     {8, 40},
	"claude-haiku-5-5":  {0.10, 0.50},
	"claude-sonnet-5-5": {2, 10},
	"claude-opus-5-5":   {4, 20},
	"claude-fable-5-2":  {8, 40},
}

// OfficialTokenPrice returns the official input and output price in US
// dollars per 1M tokens, if known.
func OfficialTokenPrice(model string) (input, output float64, ok bool) {
	p, ok := officialTokenPrices[strings.ToLower(strings.TrimSpace(model))]
	return p[0], p[1], ok
}

// SitePointsPerUSD is how many points a site price of input points per 1K
// tokens means per official dollar, or 0 when the official price is unknown.
func SitePointsPerUSD(model string, input float32) float64 {
	official, _, ok := OfficialTokenPrice(model)
	if !ok || official <= 0 || input <= 0 {
		return 0
	}
	return float64(input) * 1000 / official
}
