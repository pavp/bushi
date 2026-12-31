package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/execrun"
)

// modelsTimeout covers a service that starts for this call and loads its providers.
const modelsTimeout = 30 * time.Second

// ReadModels asks OpenCode for the chat models it offers in dir, grouped by provider. A model's variants are its efforts.
func ReadModels(ctx context.Context, dir string) ([]content.Model, error) {
	// The list below is empty while the providers load; this command waits for them, but prints no variants.
	if _, err := execrun.Exec(ctx, []string{"opencode", "models"}, modelsTimeout); err != nil {
		return nil, err
	}
	// OpenCode loads providers by the real directory; asked for a link to it, it answers before they are ready.
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	query := url.Values{"location[directory]": {dir}}
	res, err := execrun.Exec(ctx, []string{"opencode", "api", "get", "/api/model?" + query.Encode()}, modelsTimeout)
	if err != nil {
		return nil, err
	}
	var list struct {
		Data []struct {
			ID, Name, ProviderID, Type string
			Enabled                    bool
			Variants                   []struct{ ID string }
		}
	}
	if err := json.Unmarshal(res.Stdout, &list); err != nil {
		return nil, fmt.Errorf("could not read OpenCode's model list: %w", err)
	}
	var models []content.Model
	// A model of a provider the user configured carries no type.
	for _, m := range list.Data {
		if !m.Enabled || (m.Type != "" && m.Type != "chat") {
			continue
		}
		model := content.Model{ID: m.ProviderID + "/" + m.ID, Name: m.Name, EffortOptional: true}
		for _, v := range m.Variants {
			model.Efforts = append(model.Efforts, v.ID)
		}
		models = append(models, model)
	}
	if len(models) == 0 {
		return nil, errors.New("OpenCode lists no models")
	}
	slices.SortFunc(models, func(a, b content.Model) int { return strings.Compare(a.ID, b.ID) })
	return models, nil
}

// Models is OpenCode's own list, empty when it could not be read: an override is then written unchecked.
func (a Adapter) Models() []content.Model {
	models, err := a.Catalog()
	if err != nil {
		return nil
	}
	return models
}

var providerModel = regexp.MustCompile(`^[^/#]+/[^#]+$`)

// ValidModel reports whether model has the provider/model form.
func ValidModel(model string) bool { return providerModel.MatchString(model) }

// CheckOverride refuses what an agent cannot be given: OpenCode drops the whole agent over a model it cannot parse.
func (a Adapter) CheckOverride(agent, model, effort string) error {
	names := append(content.AgentNames(), vocabulary.GeneralAgent)
	switch {
	case !slices.Contains(names, agent):
		return fmt.Errorf("%s is an agent of Claude Code; on OpenCode set one of %s", agent, strings.Join(names, ", "))
	case model == "":
		return fmt.Errorf("%s: effort %q needs a model on OpenCode, where it is a variant of the model", agent, effort)
	case !ValidModel(model):
		return fmt.Errorf("%s: model %q is not in OpenCode's provider/model form; opencode models lists them", agent, model)
	}
	return nil
}
