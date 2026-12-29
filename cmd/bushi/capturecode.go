package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/capture"
)

// readCall reads a's program and the result of running it, saved at path.
func readCall(a captureArgs, path string) (capture.Call, error) {
	c := capture.Call{File: filepath.Base(a.code)}
	var err error
	if c.Code, err = os.ReadFile(a.code); err != nil {
		return c, err
	}
	if strings.TrimSpace(string(c.Code)) == "" {
		return c, errors.New(a.code + " is empty")
	}
	c.Result, err = os.ReadFile(path)
	return c, err
}

func captureCode(a captureArgs, stdout, stderr io.Writer) int {
	c, err := readCall(a, a.file)
	if err == nil {
		card := capture.NewCallCard(c)
		var f capturedFile
		if f, err = writeImage(a.out, card.Render(), card.Describe()); err == nil {
			return printJSON(stdout, f)
		}
	}
	fmt.Fprintf(stderr, "bushi capture term: %v\n", err)
	return 1
}

func captureCodeDiff(a captureArgs, stdout, stderr io.Writer) int {
	report, err := writeCodePair(a)
	if err != nil {
		fmt.Fprintf(stderr, "bushi capture diff: %v\n", err)
		return 1
	}
	return printJSON(stdout, report)
}

func writeCodePair(a captureArgs) (report pairReport, err error) {
	before, err := readCall(a, a.files[0])
	if err != nil {
		return report, err
	}
	after, err := readCall(a, a.files[1])
	if err != nil {
		return report, err
	}
	b, c, side := capture.NewCallPair(before, after)
	report.Layout = map[bool]string{true: layoutSideBySide, false: layoutStacked}[side]
	if b.Marked() {
		report.Changed.Before, report.Changed.After = 1, 1
	}
	if report.Before, err = writeImage(a.out+"-before.png", b.Render(), "Before: "+b.Describe()); err != nil {
		return report, err
	}
	report.After, err = writeImage(a.out+"-after.png", c.Render(), "After: "+c.Describe())
	return report, err
}
