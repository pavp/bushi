package content

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Digest identifies what this binary would install, so a hook can tell the install is stale without
// hashing disk. It covers core desired state and the adapter's render version, never rendered output,
// because rendered hook commands carry a machine-specific path.
func Digest(renderVersion int) (string, error) {
	state, err := Desired(DefaultThresholds, Features{})
	if err != nil {
		return "", err
	}
	return digestOf(state, renderVersion)
}

func digestOf(state DesiredState, renderVersion int) (string, error) {
	data, err := json.Marshal(struct {
		State         DesiredState
		Style         string
		Sections      sectionNames
		RenderVersion int
	}{state, StyleDescription, Sections, renderVersion})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}
