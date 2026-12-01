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
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, `publish: "always" is invalid`) || !strings.Contains(r.Errors[0].Text, "write end or slice") {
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
