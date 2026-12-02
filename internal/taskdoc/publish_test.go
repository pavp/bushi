package taskdoc

import (
	"strings"
	"testing"
)

func withPublish(line string) []byte {
	return with(strings.Replace(validFrontmatter, "delivery: chain\n", "delivery: chain\n"+line, 1), validBody)
}

func TestPublishKeyIsOptional(t *testing.T) {
	if r := Check("demo", with(validFrontmatter, validBody)); len(r.Errors) != 0 {
		t.Errorf("document without publish: errors %v", r.Errors)
	}
}

func TestPublishAcceptsEndOrSlice(t *testing.T) {
	for _, line := range []string{"publish:\n", "publish: end\n", "publish: slice\n"} {
		if r := Check("demo", withPublish(line)); len(r.Errors) != 0 || len(r.Warnings) != 0 {
			t.Errorf("%q: errors %v, warnings %v", line, r.Errors, r.Warnings)
		}
	}
}

func TestPublishRejectsOtherValues(t *testing.T) {
	r := Check("demo", withPublish("publish: always\n"))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, `publish: "always" is invalid`) || !strings.Contains(r.Errors[0].Text, "write end, slice or substack") {
		t.Errorf("errors = %v", r.Errors)
	}
}

func TestPublishFollowsDelivery(t *testing.T) {
	fm := strings.Replace(validFrontmatter, "delivery: chain\n", "publish: end\ndelivery: chain\n", 1)
	r := Check("demo", with(fm, validBody))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "out of order") {
		t.Errorf("errors = %v", r.Errors)
	}
}

func TestScaffoldOffersPublish(t *testing.T) {
	if src := (Scaffold{Name: "demo"}).Render(); !strings.Contains(src, "\ndelivery:\npublish:\nsubstacks:\n") {
		t.Errorf("scaffold lacks an empty publish key after delivery:\n%s", src)
	}
}

// planPublishing returns a valid three-slice plan with the given substacks and publish values; "-" omits the line.
func planPublishing(substacks, publish string) []byte {
	src := string(planWith(3, substacks))
	if publish != "-" {
		src = strings.Replace(src, "delivery: chain\n", "delivery: chain\npublish: "+publish+"\n", 1)
	}
	return []byte(strings.Replace(src, "publish: \n", "publish:\n", 1))
}

func TestPublishSubstackNeedsSubstackCuts(t *testing.T) {
	if r := Check("demo", planPublishing("1", "substack")); len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Errorf("publish: substack with substacks 1: errors %v, warnings %v", r.Errors, r.Warnings)
	}
	for _, substacks := range []string{"none", "-"} {
		r := Check("demo", planPublishing(substacks, "substack"))
		if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "publish: substack needs substacks to list the slices each substack ends after") {
			t.Errorf("publish: substack with substacks %q: errors %v", substacks, r.Errors)
		}
	}
}

func TestPublishDefaultsToSubstackWhenSubstacksAreCut(t *testing.T) {
	for _, c := range []struct{ substacks, publish, want string }{
		{"1", "", "substack"},
		{"1", "-", "substack"},
		{"1", "end", "end"},
		{"1", "slice", "slice"},
		{"none", "", "end"},
		{"-", "-", "end"},
		{"-", "slice", "slice"},
	} {
		if got := Publish(planPublishing(c.substacks, c.publish)); got != c.want {
			t.Errorf("substacks %q, publish %q: Publish = %q, want %q", c.substacks, c.publish, got, c.want)
		}
	}
}
