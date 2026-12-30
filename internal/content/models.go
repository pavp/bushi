package content

import (
	"fmt"
	"slices"
	"strings"
)

// EffortLevels lists every effort level a runtime accepts, lowest first.
var EffortLevels = []string{"low", "medium", "high", "xhigh", "max"}

// Model is one entry of an adapter's model catalog; no Efforts means the model has no effort setting.
// An Alias names a model family whose current version the runtime picks, rather than a pinned version.
type Model struct {
	ID string
	// Name is what the runtime calls the model, empty when it gives none.
	Name    string
	Efforts []string
	Alias   bool
	// EffortOptional means the model has a default effort of its own, so an override may leave it out.
	EffortOptional bool
}

// AgentNames returns, in install order, the agents of Bushi whose model and effort the user sets.
func AgentNames() []string {
	out := make([]string, 0, len(agentSpecs))
	for _, s := range agentSpecs {
		if OverrideName(s.name) == s.name {
			out = append(out, s.name)
		}
	}
	return out
}

// OverrideName is the agent whose model and effort the named one runs with.
func OverrideName(name string) string {
	if name == reviewLens {
		return "bushi-reviewer"
	}
	return name
}

// CheckOverride validates a model and effort pair against a catalog. Only a pinned catalog model
// that supports effort without one is an error: the session effort does not carry over to it.
func CheckOverride(catalog []Model, model, effort string) (warnings []string, err error) {
	if model == "" {
		return nil, nil
	}
	base, _, _ := strings.Cut(model, "[")
	i := slices.IndexFunc(catalog, func(m Model) bool { return m.ID == base })
	if i < 0 {
		return []string{fmt.Sprintf("model %q is not in the catalog; it is written as given and its effort is not checked", model)}, nil
	}
	efforts := catalog[i].Efforts
	switch {
	case len(efforts) == 0 && effort != "":
		return []string{fmt.Sprintf("model %q does not support effort; %q is ignored", model, effort)}, nil
	case len(efforts) == 0:
		return nil, nil
	case effort == "" && catalog[i].EffortOptional:
		return nil, nil
	case effort == "":
		return nil, fmt.Errorf("model %q needs an effort (one of %s)", model, strings.Join(efforts, ", "))
	case !slices.Contains(efforts, effort) && catalog[i].EffortOptional:
		return []string{fmt.Sprintf("model %q has no %q effort; it has %s", model, effort, strings.Join(efforts, ", "))}, nil
	case !slices.Contains(efforts, effort):
		return []string{fmt.Sprintf("model %q has no %q effort; it runs as %s", model, effort, fallback(efforts, effort))}, nil
	}
	return nil, nil
}

// DropsEffort reports whether an override of model is written without its effort: the model has no levels, and its
// runtime would read the effort as part of the model's name.
func DropsEffort(catalog []Model, model string) bool {
	return slices.ContainsFunc(catalog, func(m Model) bool { return m.ID == model && m.EffortOptional && len(m.Efforts) == 0 })
}

func fallback(supported []string, effort string) string {
	out := supported[0]
	for _, l := range EffortLevels[:slices.Index(EffortLevels, effort)] {
		if slices.Contains(supported, l) {
			out = l
		}
	}
	return out
}
