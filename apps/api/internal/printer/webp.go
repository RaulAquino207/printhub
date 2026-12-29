package printer

import "encoding/binary"

// checkWebP does what tryDecode does for the other formats, as far as the
// standard library allows: it cannot decode WebP. A WebP file is a list of
// chunks that say their size, so a missing part shows without decoding.
func checkWebP(data []byte) (reason string) {
	_, content, _, ok := nextChunk(data)
	if !ok || len(content) < len("WEBP") {
		return ReasonUnsupportedImage
	}
	hasImage := false
	rest := content[len("WEBP"):]
	for len(rest) > 0 {
		var name string
		var chunk []byte
		if name, chunk, rest, ok = nextChunk(rest); !ok {
			return ReasonUnsupportedImage
		}
		width, height := webpSize(name, chunk)
		if tooManyPixels(width, height) {
			return ReasonTooManyPixels
		}
		if name != "VP8X" && width > 0 && height > 0 {
			hasImage = true
		}
	}
	if !hasImage {
		return ReasonUnsupportedImage
	}
	return ""
}

// nextChunk splits the first chunk from the rest: a name of four letters, the
// size of the content, and the content, filled up to an even size. It is not ok
// when the data ends before the chunk does.
func nextChunk(data []byte) (name string, content, rest []byte, ok bool) {
	const header = 8
	if len(data) < header {
		return "", nil, nil, false
	}
	size := binary.LittleEndian.Uint32(data[4:])
	if uint64(size) > uint64(len(data)-header) {
		return "", nil, nil, false
	}
	end := header + int(size)
	return string(data[:4]), data[header:end], data[min(end+end%2, len(data)):], true
}

// webpSize reads the size of the image from the chunks that have it: the canvas
// (VP8X) and the image itself, lossy (VP8) or lossless (VP8L). It is zero for
// the other chunks.
func webpSize(name string, chunk []byte) (width, height int) {
	switch {
	case name == "VP8X" && len(chunk) >= 10:
		return 1 + uint24(chunk[4:]), 1 + uint24(chunk[7:])
	case name == "VP8 " && len(chunk) >= 10 && string(chunk[3:6]) == "\x9d\x01\x2a":
		const mask = 1<<14 - 1
		return int(binary.LittleEndian.Uint16(chunk[6:])) & mask, int(binary.LittleEndian.Uint16(chunk[8:])) & mask
	case name == "VP8L" && len(chunk) >= 5 && chunk[0] == 0x2f:
		const mask = 1<<14 - 1
		bits := int(binary.LittleEndian.Uint32(chunk[1:]) & (1<<28 - 1))
		return 1 + bits&mask, 1 + bits>>14
	}
	return 0, 0
}

func uint24(b []byte) int {
	return int(b[0]) | int(b[1])<<8 | int(b[2])<<16
}
