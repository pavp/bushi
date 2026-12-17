package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/pavp/bushi/internal/capture"
)

// htmlCap keeps an Evidence page well under the size GitHub accepts for an artifact body, which lies between
// 12 and 16 MiB.
const htmlCap = 8 << 20

// captureHTML writes the Evidence page for the evidence block at path, reading its images next to it; a block
// it cannot read whole, or a page over htmlCap, writes no file.
func captureHTML(path, out string, stdout, stderr io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(stderr, "bushi capture html: %v\n", err)
		return 1
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return fail(err)
	}
	b, err := capture.ParseBlock(string(src))
	if err != nil {
		return fail(fmt.Errorf("%s: %w", path, err))
	}
	page, err := capture.RenderHTML(b, filepath.Dir(path))
	if err != nil {
		return fail(err)
	}
	if len(page) > htmlCap {
		return fail(fmt.Errorf("%s over %s", mib(len(page)), mib(htmlCap)))
	}
	if err := os.WriteFile(out, page, 0o644); err != nil {
		return fail(err)
	}
	return printJSON(stdout, struct {
		File  string `json:"file"`
		Bytes int    `json:"bytes"`
		Cards int    `json:"cards"`
	}{out, len(page), len(b.Cards)})
}

func mib(n int) string {
	return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
}
