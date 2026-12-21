package pi

import (
	"encoding/json"
	"path/filepath"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

// Render lays Bushi out as a local Pi package under the agent directory, files first, so settings.json
// never names a package that is not yet on disk.
func (a Adapter) Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	pkg := filepath.Join(a.Dir, filepath.FromSlash(PackageSource))
	manifestJSON, err := json.MarshalIndent(map[string]any{
		"name":     "bushi",
		"private":  true,
		"keywords": []string{"pi-package"},
		"pi":       map[string]any{"skills": []string{"./skills"}},
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	out := []plan.Desired{file("package.json", filepath.Join(pkg, "package.json"), string(manifestJSON)+"\n")}
	for _, s := range state.Skills {
		for _, f := range s.Files {
			out = append(out, file("skill."+s.Name+"/"+f.Path, filepath.Join(pkg, "skills", s.Name, filepath.FromSlash(f.Path)), f.Content))
		}
	}
	entry, err := jsonElement("settings.packages.bushi", filepath.Join(a.Dir, "settings.json"), []string{"packages"}, PackageSource)
	if err != nil {
		return nil, err
	}
	return append(out, entry), nil
}

func file(id, path, content string) plan.Desired {
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: manifest.KindFile, File: path, Hash: manifest.HashBytes([]byte(content))},
		Content: []byte(content),
	}
}

// jsonElement is a string element of a settings array, found again by its own value.
func jsonElement(id, path string, jsonPath []string, value string) (plan.Desired, error) {
	raw, err := json.Marshal(value)
	if err != nil {
		return plan.Desired{}, err
	}
	hash, err := manifest.HashJSON(raw)
	if err != nil {
		return plan.Desired{}, err
	}
	return plan.Desired{
		Entry:   manifest.Entry{ID: id, Kind: manifest.KindJSONElement, File: path, JSONPath: jsonPath, Match: value, Hash: hash},
		Content: raw,
	}, nil
}
