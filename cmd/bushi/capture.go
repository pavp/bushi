package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/capture"
)

const captureUsage = "usage: bushi capture term --out <file.png> -- <command> [<arg>...]\n" +
	"       bushi capture term --out <file.png> --file <saved> (--command <text> | --title <text>)\n" +
	"       bushi capture term --out <file.png> --file <saved> --request \"<method> <path>\" [--as <role>] [--header <name>]...\n" +
	"       bushi capture term --out <file.png> --file <saved> --session <request>\n" +
	"       bushi capture term --out <file.png> --file <saved.csv> --table <name>\n" +
	"       bushi capture term --out <file.png> --file <saved> --code <program>\n" +
	"       bushi capture diff --out <prefix> (--command <text> | --title <text>) <before> <after>\n" +
	"       bushi capture diff --out <prefix> --request \"<method> <path>\" [--as <role> [--as <role>]] [--header <name>]... <before> <after>\n" +
	"       bushi capture diff --out <prefix> --session <request> <before> <after>\n" +
	"       bushi capture diff --out <prefix> --table <name> <before.csv> <after.csv>\n" +
	"       bushi capture diff --out <prefix> --code <program> <before> <after>\n" +
	"       bushi capture measure --out <file.png> --title <workload> <before> <after>\n" +
	"       bushi capture run --out <saved> -- <command> [<arg>...]\n" +
	"       bushi capture web --out <file.png> --path <path> [--size <width>x<height>] [--per-row <1|2|3>] <screenshot>\n" +
	"       bushi capture check <pr-block.md>\n" +
	"       bushi capture html <pr-block.md> --out <file.html>"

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

// captureArgs holds what bushi capture was given; each subcommand checks which of them it accepts.
type captureArgs struct {
	out, file string
	// head is the card's first line: the command or the title.
	head capture.Card
	// request replaces head for a saved HTTP response; roles and headers go only with it.
	request        string
	roles, headers []string
	// session is the request a saved answer replies to.
	session string
	// table is the name of the table the saved rows are of.
	table string
	// code is the program that printed the saved result.
	code string
	argv []string
	// dashed is set by "--", which only a command to run may follow.
	dashed bool
	files  []string
}

func runCapture(args []string, stdout, stderr io.Writer) int {
	if len(args) == 2 && args[0] == "check" && !strings.HasPrefix(args[1], "-") {
		return captureCheck(args[1], stdout, stderr)
	}
	if len(args) > 0 && args[0] == "web" {
		return captureWeb(args[1:], stdout, stderr)
	}
	if len(args) > 0 {
		a, ok := parseCapture(args[1:])
		// Exactly one of --command and --title names the input of output this command did not run.
		oneHead := (a.head.Command == "") != (a.head.Title == "")
		plain := a.head.Command == "" && a.head.Title == "" && !a.dashed
		// A look of its own takes no other head.
		look := plain && a.request == "" && len(a.roles)+len(a.headers) == 0 && oneOf(a.session, a.table, a.code)
		one := look && args[0] == "term" && a.file != "" && len(a.files) == 0
		two := look && args[0] == "diff" && a.file == "" && len(a.files) == 2
		switch {
		case !ok || a.out == "":
		case a.session != "" && one:
			return captureSession(a, stdout, stderr)
		case a.session != "" && two:
			return captureSessionDiff(a, stdout, stderr)
		case a.table != "" && one:
			return captureTable(a, stdout, stderr)
		case a.table != "" && two:
			return captureTableDiff(a, stdout, stderr)
		case a.code != "" && one:
			return captureCode(a, stdout, stderr)
		case a.code != "" && two:
			return captureCodeDiff(a, stdout, stderr)
		case a.session != "" || a.table != "" || a.code != "":
		case args[0] == "measure" && a.head.Title != "" && a.head.Command == "" && a.request == "" && len(a.roles)+len(a.headers) == 0 && a.file == "" && !a.dashed && len(a.files) == 2:
			return captureMeasure(a, stdout, stderr)
		case a.request != "" && plain && args[0] == "term" && a.file != "" && len(a.files) == 0 && len(a.roles) <= 1:
			return captureRequest(a, stdout, stderr)
		case a.request != "" && plain && args[0] == "diff" && a.file == "" && len(a.files) == 2 && len(a.roles) <= 2:
			return captureRequestDiff(a, stdout, stderr)
		case a.request != "" || len(a.roles)+len(a.headers) > 0:
		case args[0] == "term" && len(a.argv) > 0 && a.file == "" && a.head.Command == "" && a.head.Title == "" && len(a.files) == 0:
			return captureTerm(a.out, a.argv, stdout, stderr)
		case args[0] == "run" && len(a.argv) > 0 && a.file == "" && a.head.Command == "" && a.head.Title == "" && len(a.files) == 0:
			return captureRun(a.out, a.argv, stdout, stderr)
		case args[0] == "term" && a.file != "" && oneHead && !a.dashed && len(a.files) == 0:
			return captureSaved(a.out, a.file, a.head, stdout, stderr)
		case args[0] == "diff" && oneHead && a.file == "" && !a.dashed && len(a.files) == 2:
			return captureDiff(a.out, a.head, a.files[0], a.files[1], stdout, stderr)
		case args[0] == "html" && a.file == "" && a.head.Command == "" && a.head.Title == "" && !a.dashed && len(a.files) == 1:
			return captureHTML(a.files[0], a.out, stdout, stderr)
		}
	}
	fmt.Fprintln(stderr, captureUsage)
	return 2
}

// oneOf reports whether exactly one of values is set.
func oneOf(values ...string) bool {
	n := 0
	for _, v := range values {
		if v != "" {
			n++
		}
	}
	return n == 1
}

func parseCapture(args []string) (a captureArgs, ok bool) {
	flags := map[string]*string{"--out": &a.out, "--file": &a.file, "--command": &a.head.Command, "--title": &a.head.Title, "--request": &a.request, "--session": &a.session, "--table": &a.table, "--code": &a.code}
	lists := map[string]*[]string{"--as": &a.roles, "--header": &a.headers}
	for i := 0; i < len(args); i++ {
		dst, isFlag := flags[args[i]]
		list, isList := lists[args[i]]
		switch {
		case isList && i+1 < len(args) && args[i+1] != "":
			*list = append(*list, args[i+1])
			i++
		case isFlag && i+1 < len(args):
			*dst = args[i+1]
			i++
		case args[i] == "--":
			a.argv, a.dashed = args[i+1:], true
			return a, true
		case strings.HasPrefix(args[i], "-"):
			return a, false
		default:
			a.files = append(a.files, args[i])
		}
	}
	return a, true
}

// describe names what a card shows, for its alt text.
func describe(head capture.Card) string {
	if head.Title != "" {
		return head.Title
	}
	return "terminal output of " + head.Command
}

func captureTerm(out string, argv []string, stdout, stderr io.Writer) int {
	output, exit, err := capture.Run(argv)
	if err != nil {
		fmt.Fprintf(stderr, "bushi capture term: %v\n", err)
		return 1
	}
	command := strings.Join(argv, " ")
	card := capture.Card{Command: command, Grid: capture.Parse(output), Exit: &exit}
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

func captureSaved(out, path string, head capture.Card, stdout, stderr io.Writer) int {
	output, err := os.ReadFile(path)
	if err == nil {
		err = echoedCommand(head, path, output)
	}
	if err == nil {
		head.Grid, head.Exit = capture.Parse(output), capture.SavedExit(output)
		alt := head.Title
		if alt == "" {
			alt = "Terminal output of " + head.Command
		}
		var f capturedFile
		if f, err = writeCard(out, head, fmt.Sprintf("%s, %s", alt, lines(len(head.Grid.Lines)))); err == nil {
			return printJSON(stdout, f)
		}
	}
	fmt.Fprintf(stderr, "bushi capture term: %v\n", err)
	return 1
}

func captureDiff(prefix string, head capture.Card, beforePath, afterPath string, stdout, stderr io.Writer) int {
	before, err := os.ReadFile(beforePath)
	if err == nil {
		var after []byte
		if after, err = os.ReadFile(afterPath); err == nil {
			if err = echoedCommand(head, beforePath, before); err == nil {
				err = echoedCommand(head, afterPath, after)
			}
		}
		if err == nil {
			return writePair(prefix, capture.DiffCards(head, before, after), stdout, stderr)
		}
	}
	fmt.Fprintf(stderr, "bushi capture diff: %v\n", err)
	return 1
}

// echoedCommand refuses saved output that already starts with a command line, since --command draws
// one above it; a --title card may show a session's answer that starts with "$ ".
func echoedCommand(head capture.Card, path string, output []byte) error {
	if head.Command != "" && bytes.HasPrefix(output, []byte("$ ")) {
		return fmt.Errorf("%s starts with a command line; save only the output of one request or command, --command draws the command", path)
	}
	return nil
}

type pairReport struct {
	Before  capturedFile `json:"before"`
	After   capturedFile `json:"after"`
	Layout  string       `json:"layout"`
	Changed struct {
		Before int `json:"before"`
		After  int `json:"after"`
	} `json:"changed"`
}

func writePair(prefix string, p capture.Pair, stdout, stderr io.Writer) int {
	var report pairReport
	report.Layout = map[bool]string{true: layoutSideBySide, false: layoutStacked}[p.SideBySide]
	report.Changed.Before, report.Changed.After = len(p.Before.Bands), len(p.After.Bands)
	for _, side := range []struct {
		name string
		card capture.Card
		dst  *capturedFile
	}{{"before", p.Before, &report.Before}, {"after", p.After, &report.After}} {
		label := strings.ToUpper(side.name[:1]) + side.name[1:]
		alt := fmt.Sprintf("%s: %s, %s, %d changed", label, describe(side.card), lines(len(side.card.Grid.Lines)), len(side.card.Bands))
		if r := side.card.Request; r != nil {
			alt = describeRequest(*r)
			// Two roles are not a before and an after; each names its own.
			if p.Before.Request.Role == p.After.Request.Role {
				alt = fmt.Sprintf("%s: %s, %s changed", label, alt, lines(len(side.card.Bands)))
			}
		}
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
	return writeImage(path, capture.Render(c), alt)
}

func writeImage(path string, img image.Image, alt string) (capturedFile, error) {
	if err := writePNG(path, img, alt); err != nil {
		return capturedFile{}, err
	}
	return capturedFile{File: path, Width: img.Bounds().Dx(), Height: img.Bounds().Dy(), Alt: alt}, nil
}

// writePNG writes img with alt in an iTXt chunk, so bushi capture check can tell later whether the alt
// text an evidence block gives the image is the one printed; an empty alt writes none, and the check skips it.
func writePNG(path string, img image.Image, alt string) error {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return err
	}
	encoded := b.Bytes()
	if alt == "" {
		return os.WriteFile(path, encoded, 0o644)
	}
	// The signature (8 bytes) and IHDR (25) come first; ancillary chunks may follow IHDR.
	out := slices.Concat(encoded[:33], pngChunk("iTXt", slices.Concat([]byte(capture.AltKeyword+"\x00\x00\x00\x00\x00"), []byte(alt))), encoded[33:])
	return os.WriteFile(path, out, 0o644)
}

func printJSON(stdout io.Writer, v any) int {
	b, _ := json.Marshal(v)
	fmt.Fprintf(stdout, "%s\n", b)
	return 0
}
