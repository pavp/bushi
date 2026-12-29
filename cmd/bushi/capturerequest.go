package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pavp/bushi/internal/capture"
)

// readRequest reads the response to a's request saved at path, made as role.
func readRequest(a captureArgs, path, role string) (capture.Request, error) {
	r, err := capture.ParseRequest(a.request)
	if err != nil {
		return r, err
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		return r, err
	}
	r.Role = role
	if r.Response, err = capture.ParseResponse(saved); err != nil {
		err = fmt.Errorf("%s: %w", path, err)
	}
	return r, err
}

// missingHeader refuses a header no response has, since the image would silently lack it.
func missingHeader(names []string, rs ...capture.Request) error {
	for _, name := range names {
		found := false
		for _, r := range rs {
			found = found || len(r.Response.HeaderLines(name)) > 0
		}
		if !found {
			return fmt.Errorf("no saved response has a %s header", name)
		}
	}
	return nil
}

// describeRequest names a request and its result, for its alt text.
func describeRequest(r capture.Request) string {
	as := ""
	if r.Role != "" {
		as = " as " + r.Role
	}
	return fmt.Sprintf("%s %s%s, %s", r.Method, r.Path, as, r.Response.Status())
}

func captureRequest(a captureArgs, stdout, stderr io.Writer) int {
	role := ""
	if len(a.roles) > 0 {
		role = a.roles[0]
	}
	r, err := readRequest(a, a.file, role)
	if err == nil {
		err = missingHeader(a.headers, r)
	}
	if err == nil {
		var f capturedFile
		if f, err = writeCard(a.out, capture.RequestCard(r, a.headers), describeRequest(r)); err == nil {
			return printJSON(stdout, f)
		}
	}
	fmt.Fprintf(stderr, "bushi capture term: %v\n", err)
	return 1
}

func captureRequestDiff(a captureArgs, stdout, stderr io.Writer) int {
	roles := [2]string{}
	if len(a.roles) > 0 {
		roles = [2]string{a.roles[0], a.roles[len(a.roles)-1]}
	}
	before, err := readRequest(a, a.files[0], roles[0])
	if err == nil {
		var after capture.Request
		if after, err = readRequest(a, a.files[1], roles[1]); err == nil {
			err = missingHeader(a.headers, before, after)
		}
		if err == nil {
			return writePair(a.out, capture.RequestPair(before, after, a.headers), stdout, stderr)
		}
	}
	fmt.Fprintf(stderr, "bushi capture diff: %v\n", err)
	return 1
}
