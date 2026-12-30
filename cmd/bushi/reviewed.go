package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/pavp/bushi/internal/reviewed"
)

// runReviewed prints the range no review has covered, or with --mark records one a review covered.
func runReviewed(args []string, stdout, stderr io.Writer) int {
	if len(args) == 2 && args[0] == "--mark" && args[1] != "" {
		base, head, _ := strings.Cut(args[1], "..")
		if err := reviewed.Mark(repoRoot(), base, head); err != nil {
			fmt.Fprintf(stderr, "bushi reviewed: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "recorded: the next review starts after this code")
		return 0
	}
	if len(args) != 0 {
		fmt.Fprintln(stderr, "bushi reviewed: use reviewed [--mark <base>[..<head>]]")
		return 2
	}
	next, err := reviewed.Next(repoRoot())
	switch {
	case err != nil:
		fmt.Fprintf(stderr, "bushi reviewed: %v\n", err)
		return 1
	case next.Known:
		fmt.Fprintln(stdout, "nothing new: this code is already reviewed")
	case next.Base == next.Head:
		fmt.Fprintf(stdout, "nothing to review: no change since %s\n", next.Base)
	default:
		fmt.Fprintf(stdout, "review %s..%s\n", next.Base, next.Head)
	}
	return 0
}
