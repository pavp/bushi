package content

import "testing"

func TestDesiredStateCarriesTheDocsLookupUnlessOptedOut(t *testing.T) {
	on, err := Desired(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	if on.DocsLookup == nil || on.DocsLookup.Name != "context7" || on.DocsLookup.URL != "https://mcp.context7.com/mcp" {
		t.Errorf("docs lookup = %+v", on.DocsLookup)
	}
	off, err := Desired(DefaultThresholds, Features{NoDocsLookup: true})
	if err != nil {
		t.Fatal(err)
	}
	if off.DocsLookup != nil {
		t.Errorf("opted-out docs lookup = %+v", off.DocsLookup)
	}
}
