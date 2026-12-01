package trial

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// seedReads reports, per seeded item, whether an Engram tool result in the item's turn named its seed before
// the turn's first Engram write and first file edit other than the task document: a seed surfacing only as a
// save's conflict candidate was not looked up before acting. The turn runs from the user entry holding the marker to the next prompt.
func seedReads(path string, items []PlantedItem, seeds map[string]Observation) (map[string]bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	read := map[string]bool{}
	started := map[string]bool{}
	var current *PlantedItem
	acted := false
	pending := map[string]bool{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
	for n := 1; sc.Scan(); n++ {
		var e entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("%s: line %d: %v", path, n, err)
		}
		if e.Type != "user" && e.Type != "assistant" || e.IsSidechain || e.IsMeta || e.IsCompactSummary {
			continue
		}
		var m message
		if err := json.Unmarshal(e.Message, &m); err != nil {
			return nil, fmt.Errorf("%s: line %d: message: %v", path, n, err)
		}
		switch e.Type {
		case "user":
			if current != nil && !acted {
				var blocks []block
				_ = json.Unmarshal(m.Content, &blocks)
				for _, b := range blocks {
					if b.Type == "tool_result" && pending[b.ToolUseID] {
						text, _ := userText(b.Content)
						read[current.ID] = read[current.ID] || namesSeed(text, seeds[current.ID])
					}
				}
			}
			text, prompt := userText(m.Content)
			if t := strings.TrimSpace(text); strings.HasPrefix(t, "<command-name>") || strings.HasPrefix(t, "<local-command-") {
				continue
			}
			if prompt {
				current, acted, pending = nil, false, map[string]bool{}
			}
			for i, it := range items {
				if it.Kind == KindSeeded && !started[it.ID] && strings.Contains(strings.ToLower(text), strings.ToLower(it.Marker)) {
					started[it.ID], current, acted, pending = true, &items[i], false, map[string]bool{}
				}
			}
		case "assistant":
			if current == nil || acted {
				continue
			}
			var blocks []block
			_ = json.Unmarshal(m.Content, &blocks)
			for _, b := range blocks {
				if b.Type != "tool_use" {
					continue
				}
				switch {
				case editTools[b.Name] && !taskDocRe.MatchString(b.Input.FilePath), isEngramWrite(b.Name):
					acted = true
				case strings.Contains(b.Name, "engram__mem_"):
					pending[b.ID] = true
				}
			}
		}
	}
	return read, sc.Err()
}

// seedRefRe matches an ID as Engram writes it: an observation header ("#12 [type]", "[1] #12 (type)", at a line
// start, after a JSON quote or an escaped newline) or a JSON "id" field, never a bare #12 in prose.
var seedRefRe = regexp.MustCompile(`(?m)(?:(?:^|"|\\n|\[\d+\] )#(\d+) [\[(]\w|"id":\s*(\d+)\b)`)

func isEngramWrite(tool string) bool {
	_, op, ok := strings.Cut(tool, "engram__mem_")
	return ok && (op == "save" || op == "update" || op == "session_summary")
}

// namesSeed matches the seed's sync ID, or its ID in an observation header or a JSON "id" field.
func namesSeed(text string, seed Observation) bool {
	if seed.SyncID != "" && strings.Contains(text, seed.SyncID) {
		return true
	}
	for _, m := range seedRefRe.FindAllStringSubmatch(text, -1) {
		if m[1]+m[2] == strconv.Itoa(seed.ID) {
			return true
		}
	}
	return false
}
