package hooklog

import (
	"encoding/json"
	"path/filepath"
	"time"
)

// Denial is one rule a hook refused a call by, or only gave a notice for. It never holds the reason's text,
// which can name secrets.
type Denial struct {
	Time      time.Time `json:"time"`
	Session   string    `json:"session"`
	Event     string    `json:"event"`
	Rule      string    `json:"rule"`
	AgentType string    `json:"agent_type"`
	// Notice reports that the rule's level let the call go on.
	Notice bool `json:"notice,omitempty"`
}

func DenialsPath(configDir string) string { return filepath.Join(configDir, "bushi", "denials.log") }

// AppendDenials writes one JSON line per denial in a single append, capped and rotated as the hook log.
func AppendDenials(configDir string, ds []Denial) error {
	var data []byte
	for _, d := range ds {
		line, err := json.Marshal(d)
		if err != nil {
			return err
		}
		data = append(append(data, line...), '\n')
	}
	return appendRotating(DenialsPath(configDir), data)
}

// DenialsSince returns the denials logged at or after t, oldest first; an unreadable line is skipped.
func DenialsSince(configDir string, t time.Time) ([]Denial, error) {
	var out []Denial
	err := scan(DenialsPath(configDir), func(line string) {
		var d Denial
		if json.Unmarshal([]byte(line), &d) == nil && !d.Time.Before(t) {
			out = append(out, d)
		}
	})
	return out, err
}
