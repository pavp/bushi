package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"

	"github.com/pavp/bushi/internal/capture"
)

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
	alt, ok, err := capture.AltInPNG(data)
	if errors.Is(err, capture.ErrNotPNG) {
		return "", false, fmt.Errorf("%s is not a PNG", path)
	}
	if err != nil {
		return "", false, fmt.Errorf("%s: %w", path, err)
	}
	return alt, ok, nil
}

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
	for _, at := range capture.ImageRef.FindAllStringSubmatchIndex(text, -1) {
		raw, found := capture.ImageAlt(text, at[0])
		if !found {
			continue
		}
		name := text[at[2]:at[3]]
		alt := capture.UnescapeMarkdown(raw)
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
