package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pavp/bushi/internal/capture"
)

// maxAsked keeps a long request from filling the alt text.
const maxAsked = 80

// writeSession draws the answer to request saved at path; side is "Before", "After" or empty.
func writeSession(out, request, path, side string) (capturedFile, error) {
	saved, err := os.ReadFile(path)
	if err != nil {
		return capturedFile{}, err
	}
	s := capture.Session{Request: request, Answer: string(saved)}
	if strings.TrimSpace(s.Answer) == "" {
		return capturedFile{}, errors.New(path + " holds no answer")
	}
	asked := []rune(s.Asked())
	if len(asked) > maxAsked {
		asked = append(asked[:maxAsked-1], '…')
	}
	alt := fmt.Sprintf("Answer to “%s”, %d words", string(asked), s.Words())
	if side != "" {
		alt = side + ": a" + alt[1:]
	}
	return writeImage(out, capture.RenderSession(s), alt)
}

func captureSession(a captureArgs, stdout, stderr io.Writer) int {
	f, err := writeSession(a.out, a.session, a.file, "")
	if err != nil {
		fmt.Fprintf(stderr, "bushi capture term: %v\n", err)
		return 1
	}
	return printJSON(stdout, f)
}

// captureSessionDiff draws two answers to one request; two answers never match line by line, so nothing is marked.
func captureSessionDiff(a captureArgs, stdout, stderr io.Writer) int {
	report := pairReport{Layout: layoutStacked}
	for i, dst := range []*capturedFile{&report.Before, &report.After} {
		side := []string{"Before", "After"}[i]
		f, err := writeSession(a.out+"-"+strings.ToLower(side)+".png", a.session, a.files[i], side)
		if err != nil {
			fmt.Fprintf(stderr, "bushi capture diff: %v\n", err)
			return 1
		}
		*dst = f
	}
	return printJSON(stdout, report)
}
