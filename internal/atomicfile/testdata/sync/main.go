// Command sync is a program outside go test: it exits 0 when Sync reaches the disk, which fails for a closed file.
package main

import (
	"os"

	"github.com/pavp/bushi/internal/atomicfile"
)

func main() {
	f, err := os.CreateTemp("", "sync")
	if err != nil {
		os.Exit(2)
	}
	os.Remove(f.Name())
	f.Close()
	if atomicfile.Sync(f) == nil {
		os.Exit(1)
	}
}
