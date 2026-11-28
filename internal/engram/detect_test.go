package engram

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/execrun"
)

func runner(out string, err error) execrun.Runner {
	return func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
		if strings.Join(argv[1:], " ") != "version" {
			return execrun.Result{}, errors.New("unexpected argv " + strings.Join(argv, " "))
		}
		return execrun.Result{Stdout: []byte(out)}, err
	}
}

func found(path string) func(string) (string, error) {
	return func(name string) (string, error) {
		if name != "engram" {
			return "", errors.New("looked up " + name)
		}
		if path == "" {
			return "", errors.New("not found")
		}
		return path, nil
	}
}

func TestDetect(t *testing.T) {
	tests := []struct {
		name, path, out string
		runErr          error
		want            Status
		version         string
	}{
		{"missing", "", "", nil, Missing, ""},
		{"current", "/b/engram", "engram 3.7.2\n", nil, Current, "3.7.2"},
		{"at the floor", "/b/engram", "engram v1.4.0\n", nil, Current, "1.4.0"},
		{"below the floor", "/b/engram", "engram 1.3.9\n", nil, BelowFloor, "1.3.9"},
		{"not a clean version", "/b/engram", "engram 1.5.0-rc1\n", nil, Unknown, ""},
		{"version fails", "/b/engram", "", errors.New("exit 1"), Unknown, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := Detect(context.Background(), runner(tt.out, tt.runErr), found(tt.path))
			if b.Status != tt.want || b.Version != tt.version || (tt.path != "" && b.Path != tt.path) {
				t.Errorf("Detect = %+v, want status %s version %q", b, tt.want, tt.version)
			}
		})
	}
}

func TestFindingWarnsWithARemedyAndNeverFails(t *testing.T) {
	cases := map[Status]string{Missing: "engram is not on PATH", BelowFloor: "older than 1.4.0", Unknown: "could not read the engram version"}
	for status, msg := range cases {
		f := Binary{Path: "/b/engram", Version: "1.3.9", Status: status, Detail: "exit 1"}.Finding()
		if f.Level != check.Warn || !strings.Contains(f.Message, msg) || f.Remedy == "" || f.ID != "engram-version" {
			t.Errorf("%s finding = %+v", status, f)
		}
	}
	ok := Binary{Path: "/b/engram", Version: "3.7.2", Status: Current}.Finding()
	if ok.Level != check.OK || !strings.Contains(ok.Message, "engram 3.7.2 at /b/engram") {
		t.Errorf("current finding = %+v", ok)
	}
}
