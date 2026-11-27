package jsonedit

import (
	"errors"
	"testing"
)

func TestApplyRunsOperationsInOrder(t *testing.T) {
	doc := []byte("{\n  \"theme\": \"dark\",\n  \"outputStyle\": \"Neutral\"\n}\n")
	ops := []Op{
		SetOp([]string{"outputStyle"}, []byte(`"bushi"`)),
		AppendOp([]string{"hooks", "SessionStart"}, []byte(`{"hooks":[{"type":"command","command":"bushi hook session-start"}]}`)),
		DeleteOp([]string{"theme"}),
	}
	got, err := Apply(doc, ops)
	if err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if v, _, _ := Get(got, []string{"outputStyle"}); string(v) != `"bushi"` {
		t.Errorf("outputStyle = %s", v)
	}
	if _, ok, _ := Get(got, []string{"theme"}); ok {
		t.Error("theme still present")
	}
	if _, ok, _ := Get(got, []string{"hooks", "SessionStart"}); !ok {
		t.Error("hook entry missing")
	}
}

func TestApplyRejectsMalformedDocumentWithoutResult(t *testing.T) {
	got, err := Apply([]byte(`{"a": `), []Op{SetOp([]string{"a"}, []byte("1"))})
	if !errors.Is(err, ErrMalformed) {
		t.Fatalf("err = %v, want ErrMalformed", err)
	}
	if got != nil {
		t.Errorf("returned %q for a malformed document", got)
	}
}

func TestCheckRejectsUnplannedDifferences(t *testing.T) {
	original := []byte(`{"a": 1, "b": 2}`)
	ops := []Op{SetOp([]string{"a"}, []byte("5"))}
	tests := []struct {
		name    string
		result  string
		wantErr bool
	}{
		{"exactly the planned change", `{"a": 5, "b": 2}`, false},
		{"formatting differences are not changes", "{\n\"a\":5,\"b\":2}", false},
		{"an unplanned member changed", `{"a": 5, "b": 3}`, true},
		{"an unplanned member removed", `{"a": 5}`, true},
		{"the planned change missing", `{"a": 1, "b": 2}`, true},
		{"result is not JSON", `{"a": 5,`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := check(original, []byte(tt.result), ops)
			if (err != nil) != tt.wantErr {
				t.Errorf("check err = %v, wantErr %v", err, tt.wantErr)
			}
			if err != nil && !errors.Is(err, ErrUnplannedChange) {
				t.Errorf("err = %v, want ErrUnplannedChange", err)
			}
		})
	}
}

func TestCheckFollowsArrayOperations(t *testing.T) {
	original := []byte(`{"ask": ["x", "y"]}`)
	ops := []Op{AppendOp([]string{"ask"}, []byte(`"z"`)), DeleteAtOp([]string{"ask"}, 0)}
	if err := check(original, []byte(`{"ask": ["y", "z"]}`), ops); err != nil {
		t.Errorf("planned array edits rejected: %v", err)
	}
	if err := check(original, []byte(`{"ask": ["x", "z"]}`), ops); err == nil {
		t.Error("wrong element removed but check passed")
	}
}
