package content

import (
	"strings"
	"testing"
)

func TestTheMemorySectionCanGoWhileEngramStays(t *testing.T) {
	f := Features{NoMemorySection: true}
	style, err := OutputStyle(DefaultThresholds, f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(style, "### Memory") || strings.Contains(style, "mem_") {
		t.Error("the style keeps the Memory section")
	}
	agents, err := Agents(DefaultThresholds, f)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		if a.Name == "bushi-writer" && !strings.Contains(a.Body, "Make no memory writes") {
			t.Error("the writer lost its memory boundary although Engram stays")
		}
	}
	state, err := Desired(DefaultThresholds, f)
	if err != nil {
		t.Fatal(err)
	}
	if !state.Memory {
		t.Error("dropping the section dropped the Engram capability")
	}
}
