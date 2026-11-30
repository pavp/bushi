package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestAnInvalidMemoryModeExitsTwoAndChangesNothing(t *testing.T) {
	for _, args := range [][]string{{"--memory-mode"}, {"--memory-mode", "auto"}, {"--memory-mode", "Model"}} {
		dir := isolate(t)
		before := snapshot(t, dir)
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"install", "--no-engram"}, args...), &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "--memory-mode takes one of model, hybrid") {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr.String())
		}
		if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
			t.Errorf("%v: the config dir changed: %v", args, after)
		}
	}
}

func TestUsageDocumentsTheMemoryMode(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "[--memory-mode model|hybrid]") {
		t.Errorf("usage does not document --memory-mode:\n%s", stdout.String())
	}
}
