package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pavp/bushi/internal/capture"
)

func captureMeasure(a captureArgs, stdout, stderr io.Writer) int {
	f, err := writeMeasurement(a)
	if err != nil {
		fmt.Fprintf(stderr, "bushi capture measure: %v\n", err)
		return 1
	}
	return printJSON(stdout, f)
}

func writeMeasurement(a captureArgs) (capturedFile, error) {
	var sides [2]capture.Runs
	for i, path := range a.files {
		saved, err := os.ReadFile(path)
		if err != nil {
			return capturedFile{}, err
		}
		if sides[i], err = capture.ParseRuns(saved); err != nil {
			return capturedFile{}, fmt.Errorf("%s: %w", path, err)
		}
	}
	m, err := capture.NewMeasurement(a.head.Title, sides[0], sides[1])
	if err != nil {
		return capturedFile{}, err
	}
	return writeImage(a.out, m.Render(), m.Describe())
}
