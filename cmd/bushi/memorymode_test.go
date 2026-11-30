package main

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestInstallRejectsTheRemovedMemoryModeFlag(t *testing.T) {
	dir := isolate(t)
	before := snapshot(t, dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install", "--no-engram", "--memory-mode", "model"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "unknown flag \"--memory-mode\"") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
	if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
		t.Errorf("the config dir changed: %v", after)
	}
	stdout.Reset()
	if code := run([]string{"help"}, &stdout, &stderr); code != 0 || strings.Contains(stdout.String(), "--memory-mode") {
		t.Errorf("usage still documents --memory-mode:\n%s", stdout.String())
	}
}
