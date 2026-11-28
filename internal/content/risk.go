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
	Text   string
}

// HighRiskItems is the one list of high-risk items; the instructions render it and bushi risk raises items by these numbers.
var HighRiskItems = []RiskItem{
	{RiskData, "data or irreversible effects that cannot be rebuilt: migrations, changing or deleting stored data, persisted format changes (not saving new records, nor a dev or test database a seed or backup rebuilds);"},
	{RiskSecurity, "security: authentication, permissions, credentials, secrets, guards, sandboxing;"},
	{RiskContracts, "contracts others consume: changing or removing a public API, CLI flag, config format, published export or shared prompt (not adding a flag, command or optional field; a requested change is not high risk by itself, an unrequested break in shared code is);"},
	{RiskConcurrency, "concurrency: locks, races, async ordering;"},
	{RiskDelivery, "delivery or environment: installers, release, CI, deploy, dependencies;"},
	{RiskUntested, "no test would catch a regression in what changes."},
}
