package main

import (
	"fmt"
	"image"
	_ "image/jpeg"
	"io"
	"os"
	"strings"

	"github.com/pavp/bushi/internal/capture"
	"github.com/pavp/bushi/internal/content"
)

// captureWeb frames a web screenshot. It prints no alt text, since only who took it knows what the page shows.
func captureWeb(args []string, stdout, stderr io.Writer) int {
	var out, path, size, file string
	perRow := "1"
	flags := map[string]*string{"--out": &out, "--path": &path, "--size": &size, "--per-row": &perRow}
	usageError := func() int {
		fmt.Fprintln(stderr, captureUsage)
		return 2
	}
	for i := 0; i < len(args); i++ {
		switch dst, isFlag := flags[args[i]]; {
		case isFlag && i+1 < len(args):
			*dst = args[i+1]
			i++
		case strings.HasPrefix(args[i], "-") || file != "":
			return usageError()
		default:
			file = args[i]
		}
	}
	shot := capture.Shot{Path: path, Published: map[string]int{
		"1": content.ImageWidths.Single, "2": content.ImageWidths.Pair, "3": content.ImageWidths.Triple}[perRow]}
	if size != "" {
		var rest string
		if n, _ := fmt.Sscanf(size+" ", "%dx%d%s", &shot.Size.X, &shot.Size.Y, &rest); n != 2 || shot.Size.X <= 0 || shot.Size.Y <= 0 {
			return usageError()
		}
	}
	if out == "" || path == "" || file == "" || shot.Published == 0 {
		return usageError()
	}
	fail := func(err error) int {
		fmt.Fprintf(stderr, "bushi capture web: %v\n", err)
		return 1
	}
	f, err := os.Open(file)
	if err != nil {
		return fail(err)
	}
	defer f.Close()
	if shot.Image, _, err = image.Decode(f); err != nil {
		return fail(fmt.Errorf("%s is not a PNG or JPEG image: %w", file, err))
	}
	img := capture.Frame(shot)
	if err := writePNG(out, img, ""); err != nil {
		return fail(err)
	}
	return printJSON(stdout, struct {
		File   string `json:"file"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}{out, img.Rect.Dx(), img.Rect.Dy()})
}
