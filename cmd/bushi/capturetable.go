package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pavp/bushi/internal/capture"
)

func readTable(path string) (capture.Table, error) {
	saved, err := os.ReadFile(path)
	if err != nil {
		return capture.Table{}, err
	}
	t, err := capture.ParseTable(saved)
	if err != nil {
		err = fmt.Errorf("%s: %w", path, err)
	}
	return t, err
}

func captureTable(a captureArgs, stdout, stderr io.Writer) int {
	t, err := readTable(a.file)
	if err == nil {
		var c capture.TableCard
		if c, err = capture.NewTableCard(a.table, t); err == nil {
			var f capturedFile
			if f, err = writeImage(a.out, c.Render(), c.Describe()); err == nil {
				return printJSON(stdout, f)
			}
		}
	}
	fmt.Fprintf(stderr, "bushi capture term: %v\n", err)
	return 1
}

func captureTableDiff(a captureArgs, stdout, stderr io.Writer) int {
	report, err := writeTablePair(a)
	if err != nil {
		fmt.Fprintf(stderr, "bushi capture diff: %v\n", err)
		return 1
	}
	return printJSON(stdout, report)
}

func writeTablePair(a captureArgs) (report pairReport, err error) {
	before, err := readTable(a.files[0])
	if err != nil {
		return report, err
	}
	after, err := readTable(a.files[1])
	if err != nil {
		return report, err
	}
	b, c, err := capture.NewTablePair(a.table, before, after)
	if err != nil {
		return report, err
	}
	report.Layout = layoutStacked
	report.Changed.Before, report.Changed.After = b.Changed(), c.Changed()
	if report.Before, err = writeImage(a.out+"-before.png", b.Render(), fmt.Sprintf("Before: %s, %d changed", b.Describe(), b.Changed())); err != nil {
		return report, err
	}
	report.After, err = writeImage(a.out+"-after.png", c.Render(), fmt.Sprintf("After: %s, %d changed", c.Describe(), c.Changed()))
	return report, err
}
