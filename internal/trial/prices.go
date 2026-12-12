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

const (
	costMetric         = "cost (USD)"
	explorerCostMetric = "explorer cost (USD)"
)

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
		u, n, err := prices.cost(s.ByModel)
		if err != nil {
			return Metric{}, 0, err
		}
		usd += u
		noOutput += n
	}
	return Metric{costMetric, usd, false}, noOutput, nil
}

// ExplorerCost prices the spend of a run's bushi-explorer launches by model, as RunCost does; a run
// without a launch costs 0. Its calls without output tokens are already counted by RunCost.
func ExplorerCost(prices Prices, sessions []Session) (Metric, error) {
	var usd float64
	for _, s := range sessions {
		for _, l := range s.Explorers {
			u, _, err := prices.cost(l.ByModel)
			if err != nil {
				return Metric{}, err
			}
			usd += u
		}
	}
	return Metric{explorerCostMetric, usd, false}, nil
}

// cost prices spend split by model in USD; noOutput counts its calls without output tokens.
func (p Prices) cost(byModel map[string]Spend) (usd float64, noOutput int, err error) {
	for _, model := range slices.Sorted(maps.Keys(byModel)) {
		pr, ok := p[model]
		if !ok {
			return 0, 0, fmt.Errorf("no price for model %q", model)
		}
		sp := byModel[model]
		usd += (float64(sp.Input)*pr.Input + float64(sp.CacheWrite)*pr.CacheWrite + float64(sp.CacheRead)*pr.CacheRead + float64(sp.Output)*pr.Output) / 1e6
		noOutput += sp.NoOutput
	}
	return usd, noOutput, nil
}
