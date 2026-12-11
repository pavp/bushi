package trial

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
)

// Price is a model's price in USD per million tokens of each tier.
type Price struct {
	Input      float64 `json:"input"`
	CacheWrite float64 `json:"cache_write"`
	CacheRead  float64 `json:"cache_read"`
	Output     float64 `json:"output"`
}

const costMetric = "cost (USD)"

// Prices maps a model id, as message.model names it, to its price.
type Prices map[string]Price

// LoadPrices reads a prices file; an unknown field is an error, so a misspelt tier is not read as free.
func LoadPrices(path string) (Prices, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var p Prices
	if err := dec.Decode(&p); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return p, nil
}

// RunCost prices one run's spend by model. Calls without output tokens are priced without output;
// noOutput counts them.
func RunCost(prices Prices, sessions []Session) (cost Metric, noOutput int, err error) {
	var usd float64
	for _, s := range sessions {
		for _, model := range slices.Sorted(maps.Keys(s.ByModel)) {
			p, ok := prices[model]
			if !ok {
				return Metric{}, 0, fmt.Errorf("no price for model %q", model)
			}
			sp := s.ByModel[model]
			usd += (float64(sp.Input)*p.Input + float64(sp.CacheWrite)*p.CacheWrite + float64(sp.CacheRead)*p.CacheRead + float64(sp.Output)*p.Output) / 1e6
			noOutput += sp.NoOutput
		}
	}
	return Metric{costMetric, usd, false}, noOutput, nil
}
