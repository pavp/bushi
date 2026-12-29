package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pavp/bushi/internal/capture"
)

func captureRun(out string, argv []string, stdout, stderr io.Writer) int {
	output, exit, err := capture.Run(argv)
	if err == nil {
		err = os.WriteFile(out, capture.WithExit(output, exit), 0o644)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi capture run: %v\n", err)
		return 1
	}
	return printJSON(stdout, struct {
		File  string `json:"file"`
		Lines int    `json:"lines"`
		Exit  int    `json:"exit"`
	}{out, len(capture.Parse(output).Lines), exit})
}
