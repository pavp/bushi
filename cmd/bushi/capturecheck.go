package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

// altKeyword names the iTXt chunk where bushi capture keeps the alt text it printed.
const altKeyword = "bushi:alt"

var pngSignature = []byte("\x89PNG\r\n\x1a\n")

func pngChunk(kind string, data []byte) []byte {
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
	chunk = append(append(chunk, kind...), data...)
	return binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
}

// storedAlt returns the alt text bushi capture kept in the PNG at path, and false for a PNG it did not draw.
func storedAlt(path string) (string, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	if !bytes.HasPrefix(data, pngSignature) {
		return "", false, fmt.Errorf("%s is not a PNG", path)
	}
	prefix := []byte(altKeyword + "\x00\x00\x00\x00\x00")
	for rest := data[len(pngSignature):]; len(rest) >= 12; {
		n := binary.BigEndian.Uint32(rest)
		if uint64(n)+12 > uint64(len(rest)) {
			return "", false, fmt.Errorf("%s: truncated PNG chunk", path)
		}
		kind, body := string(rest[4:8]), rest[8:8+n]
		if kind == "iTXt" && bytes.HasPrefix(body, prefix) {
			return string(body[len(prefix):]), true, nil
		}
		if kind == "IDAT" {
			break
		}
		rest = rest[12+n:]
	}
	return "", false, nil
}

// blockImage matches an image of an evidence block written `![<alt>](./<file>.png)`.
var blockImage = regexp.MustCompile(`!\[((?:\\.|[^\]\\])*)\]\(\./([^)\s]+\.png)\)`)

var markdownEscape = regexp.MustCompile(`\\([[:punct:]])`)

// captureCheck compares each image of the evidence block at path with the alt text bushi capture kept in it;
// images it did not draw are skipped.
func captureCheck(path string, stdout, stderr io.Writer) int {
	block, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintf(stderr, "bushi capture check: %v\n", err)
		return 1
	}
	checked, changed := 0, false
	for _, m := range blockImage.FindAllStringSubmatch(string(block), -1) {
		alt := markdownEscape.ReplaceAllString(m[1], "$1")
		want, ok, err := storedAlt(filepath.Join(filepath.Dir(path), filepath.FromSlash(m[2])))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				err = fmt.Errorf("%s: no such image next to %s", m[2], path)
			}
			fmt.Fprintf(stderr, "bushi capture check: %v\n", err)
			return 1
		}
		if !ok {
			continue
		}
		checked++
		if alt != want {
			changed = true
			fmt.Fprintf(stdout, "%s: alt text %q is not the one bushi capture printed: %q\n", m[2], alt, want)
		}
	}
	if changed {
		return 1
	}
	fmt.Fprintf(stdout, "alt text unchanged in %d image%s bushi capture drew\n", checked, map[bool]string{true: "", false: "s"}[checked == 1])
	return 0
}
