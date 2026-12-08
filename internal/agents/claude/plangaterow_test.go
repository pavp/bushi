package claude

import (
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

func TestAnUnknownRowTokenKeepsThePlanFingerprint(t *testing.T) {
	src := strings.Replace(strings.Replace(gateDoc, "DELIVERY", "stacked", 1), "BASE", "abc1234", 1)
	plain := []byte(strings.Replace(src, "  - 2 two T2\n", "  - 2 two T2 abc1234 50-90\n", 1))
	odd := []byte(strings.Replace(src, "  - 2 two T2\n", "  - 2 two T2 abc1234 50-90 owner=pat\n", 1))
	if planFingerprint(odd) != planFingerprint(plain) || coreFingerprint(odd) != coreFingerprint(plain) {
		t.Error("a row with a token the parser does not know changed the plan fingerprint")
	}
	if got, base := len(taskdoc.Check("x.md", odd).Errors), len(taskdoc.Check("x.md", plain).Errors); got <= base {
		t.Errorf("bushi task check accepts the row with an unknown token: %d errors, %d without it", got, base)
	}
}
