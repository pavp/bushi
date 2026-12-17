package capture

import (
	"bytes"
	"encoding/binary"
	"errors"
)

// AltKeyword names the iTXt chunk where bushi capture keeps the alt text it printed.
const AltKeyword = "bushi:alt"

// ErrNotPNG reports data that does not start with the PNG signature.
var ErrNotPNG = errors.New("not a PNG")

// AltInPNG returns the alt text bushi capture kept in the PNG data, and false for a PNG it did not draw.
func AltInPNG(data []byte) (string, bool, error) {
	if !bytes.HasPrefix(data, pngMagic) {
		return "", false, ErrNotPNG
	}
	prefix := []byte(AltKeyword + "\x00\x00\x00\x00\x00")
	for rest := data[len(pngMagic):]; len(rest) >= 12; {
		n := binary.BigEndian.Uint32(rest)
		if uint64(n)+12 > uint64(len(rest)) {
			return "", false, errors.New("truncated PNG chunk")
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
