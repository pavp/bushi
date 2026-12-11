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

// imageEnd matches the end of an image of an evidence block written `![<alt>](./<file>.png)`; its alt is found
// by walking back, since an alt bushi prints may hold balanced brackets, which Markdown allows.
var imageEnd = regexp.MustCompile(`\]\(\./([^)\s]+\.png)\)`)

// imageAlt returns the alt text that ends at s[end], a "]", back to the "![" that opens it.
func imageAlt(s string, end int) (string, bool) {
	depth := 0
	for i := end - 1; i >= 0; i-- {
		if escaped(s, i) {
			continue
		}
		switch s[i] {
		case ']':
			depth++
		case '[':
			if depth > 0 {
				depth--
				continue
			}
			if i > 0 && s[i-1] == '!' && !escaped(s, i-1) {
				return s[i+1 : end], true
			}
			return "", false
		}
	}
	return "", false
}

func escaped(s string, i int) bool {
	n := 0
	for j := i - 1; j >= 0 && s[j] == '\\'; j-- {
		n++
	}
	return n%2 == 1
}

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
	text := string(block)
	for _, at := range imageEnd.FindAllStringSubmatchIndex(text, -1) {
		raw, found := imageAlt(text, at[0])
		if !found {
			continue
		}
		name := text[at[2]:at[3]]
		alt := markdownEscape.ReplaceAllString(raw, "$1")
		want, ok, err := storedAlt(filepath.Join(filepath.Dir(path), filepath.FromSlash(name)))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				err = fmt.Errorf("%s: no such image next to %s", name, path)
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
			fmt.Fprintf(stdout, "%s: alt text %q is not the one bushi capture printed: %q\n", name, alt, want)
		}
	}
	if changed {
		return 1
	}
	fmt.Fprintf(stdout, "alt text unchanged in %d image%s bushi capture drew\n", checked, map[bool]string{true: "", false: "s"}[checked == 1])
	return 0
}
