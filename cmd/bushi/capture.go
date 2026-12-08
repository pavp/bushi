package main

import (
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"strings"

	"github.com/pavp/bushi/internal/capture"
)

const captureUsage = "usage: bushi capture term --out <file.png> -- <command> [<arg>...]\n" +
	"       bushi capture diff --out <prefix> --command <text> <before> <after>"

// The layout words bushi capture diff reports; the bushi-evidence skill names them.
const (
	layoutSideBySide = "side-by-side"
	layoutStacked    = "stacked"
)

type capturedFile struct {
	File   string `json:"file"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Alt    string `json:"alt"`
}

func runCapture(args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		switch args[0] {
		case "term":
			if out, argv, ok := termArgs(args[1:]); ok {
				return captureTerm(out, argv, stdout, stderr)
			}
		case "diff":
			if out, command, files, ok := diffArgs(args[1:]); ok {
				return captureDiff(out, command, files[0], files[1], stdout, stderr)
			}
		}
	}
	fmt.Fprintln(stderr, captureUsage)
	return 2
}

func termArgs(args []string) (out string, argv []string, ok bool) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--out" && i+1 < len(args):
			out = args[i+1]
			i++
		case args[i] == "--":
			argv = args[i+1:]
			return out, argv, out != "" && len(argv) > 0
		default:
			return "", nil, false
		}
	}
	return "", nil, false
}

func diffArgs(args []string) (out, command string, files []string, ok bool) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--out" && i+1 < len(args):
			out = args[i+1]
			i++
		case args[i] == "--command" && i+1 < len(args):
			command = args[i+1]
			i++
		case strings.HasPrefix(args[i], "-"):
			return "", "", nil, false
		default:
			files = append(files, args[i])
		}
	}
	return out, command, files, out != "" && command != "" && len(files) == 2
}

func captureTerm(out string, argv []string, stdout, stderr io.Writer) int {
	output, exit, err := capture.Run(argv)
	if err != nil {
		fmt.Fprintf(stderr, "bushi capture term: %v\n", err)
		return 1
	}
	command := strings.Join(argv, " ")
	card := capture.Card{Command: command, Grid: capture.Parse(output)}
	f, err := writeCard(out, card, fmt.Sprintf("Terminal output of %s, %s", command, lines(len(card.Grid.Lines))))
	if err != nil {
		fmt.Fprintf(stderr, "bushi capture term: %v\n", err)
		return 1
	}
	return printJSON(stdout, struct {
		capturedFile
		Exit int `json:"exit"`
	}{f, exit})
}

func captureDiff(prefix, command, beforePath, afterPath string, stdout, stderr io.Writer) int {
	before, err := os.ReadFile(beforePath)
	if err == nil {
		var after []byte
		if after, err = os.ReadFile(afterPath); err == nil {
			return writePair(prefix, capture.DiffCards(command, before, after), stdout, stderr)
		}
	}
	fmt.Fprintf(stderr, "bushi capture diff: %v\n", err)
	return 1
}

func writePair(prefix string, p capture.Pair, stdout, stderr io.Writer) int {
	var report struct {
		Before  capturedFile `json:"before"`
		After   capturedFile `json:"after"`
		Layout  string       `json:"layout"`
		Changed struct {
			Before int `json:"before"`
			After  int `json:"after"`
		} `json:"changed"`
	}
	report.Layout = map[bool]string{true: layoutSideBySide, false: layoutStacked}[p.SideBySide]
	report.Changed.Before, report.Changed.After = len(p.Before.Bands), len(p.After.Bands)
	for _, side := range []struct {
		name string
		card capture.Card
		dst  *capturedFile
	}{{"before", p.Before, &report.Before}, {"after", p.After, &report.After}} {
		label := strings.ToUpper(side.name[:1]) + side.name[1:]
		alt := fmt.Sprintf("%s: terminal output of %s, %s, %d changed", label, side.card.Command, lines(len(side.card.Grid.Lines)), len(side.card.Bands))
		f, err := writeCard(prefix+"-"+side.name+".png", side.card, alt)
		if err != nil {
			fmt.Fprintf(stderr, "bushi capture diff: %v\n", err)
			return 1
		}
		*side.dst = f
	}
	return printJSON(stdout, report)
}

func lines(n int) string {
	if n == 1 {
		return "1 line"
	}
	return fmt.Sprintf("%d lines", n)
}

func writeCard(path string, c capture.Card, alt string) (capturedFile, error) {
	img := capture.Render(c)
	if err := writePNG(path, img); err != nil {
		return capturedFile{}, err
	}
	return capturedFile{File: path, Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Alt: alt}, nil
}

func writePNG(path string, img image.Image) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

func printJSON(stdout io.Writer, v any) int {
	b, _ := json.Marshal(v)
	fmt.Fprintf(stdout, "%s\n", b)
	return 0
}
