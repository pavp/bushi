package content

const (
	RiskData = iota + 1
	RiskSecurity
	RiskContracts
	RiskConcurrency
	RiskDelivery
	RiskUntested
)

type RiskItem struct {
	Number int
	// Name is the short English name a reply translates beside the item's code, as "security [R2]".
	Name string
	Text string
}

// RiskLabels are the words that open a reply's risk line, one per language; any other language keeps "Risk".
var RiskLabels = []string{"Risk", "Riesgo", "Risco", "Risque", "Rischio", "Risiko"}

// RiskName returns the short name of item n, or "" for a number no item has.
func RiskName(n int) string {
	for _, it := range HighRiskItems {
		if it.Number == n {
			return it.Name
		}
	}
	return ""
}

// HighRiskItems is the one list of high-risk items; the instructions render it and bushi risk raises items by these numbers.
var HighRiskItems = []RiskItem{
	{RiskData, "irreversible data", "data or irreversible effects that cannot be rebuilt: migrations, changing or deleting stored data, persisted format changes (not saving new records, nor a dev or test database a seed or backup rebuilds);"},
	{RiskSecurity, "security", "security: authentication, permissions, credentials, secrets, guards, sandboxing;"},
	{RiskContracts, "shared contract", "contracts others consume: changing or removing a public API, CLI flag, config format, published export or shared prompt (not adding a flag, command or optional field; a requested change is not high risk by itself, an unrequested break in shared code is);"},
	{RiskConcurrency, "concurrency", "concurrency: locks, races, async ordering;"},
	{RiskDelivery, "delivery", "delivery or environment: installers, release, CI, deploy, dependencies;"},
	{RiskUntested, "untested", "no test would catch a regression in what changes."},
}
