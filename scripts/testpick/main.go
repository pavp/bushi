// Command testpick tells scripts/test.sh which tests to run: "testpick changed STORE SETUP" keeps, of the
// "directory name" lines on stdin, the tests whose dependencies changed since they passed; "testpick all" keeps
// them all, slowest first; "testpick record STORE SETUP LOGS" remembers the ones that passed.
package main

import (
	"bufio"
	"fmt"
	"os"

	"github.com/pavp/bushi/internal/testreach"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "testpick:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) < 3 || args[0] == "record" && len(args) < 4 {
		return fmt.Errorf("usage: testpick changed|all STORE SETUP, or testpick record STORE SETUP LOGS")
	}
	tests, err := testreach.ReadTests(bufio.NewScanner(os.Stdin))
	if err != nil {
		return err
	}
	store := testreach.OpenStore(args[1], args[2])
	if args[0] == "all" {
		store.SlowestFirst(tests)
	} else {
		index, err := testreach.Load(".")
		if err != nil {
			return err
		}
		if args[0] == "record" {
			if err := store.Record(index, args[3], tests); err != nil {
				return err
			}
			return store.Save(args[1])
		}
		tests = store.Changed(index, tests)
	}
	for _, t := range tests {
		fmt.Println(t.Dir, t.Name)
	}
	return nil
}
