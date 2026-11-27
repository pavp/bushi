package main

import (
	"fmt"
	"io"
	"os"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = "dev"

const usage = `Usage: bushi <command>

Commands:
  help      Show this help
  version   Print the Bushi version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version":
		fmt.Fprintf(stdout, "bushi %s\n", version)
		return 0
	default:
		fmt.Fprintf(stderr, "bushi: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}
