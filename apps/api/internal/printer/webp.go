package printer

import (
	"encoding/binary"
	"slices"
)

// The features that the VP8X chunk of a still image can announce.
const (
	webpXMP   = 0x04
	webpEXIF  = 0x08
	webpAlpha = 0x10
	webpICC   = 0x20
)

// webpChunk is one part of a WebP file.
type webpChunk struct {
	name    string // four letters
	content []byte
}

// checkWebP does what tryDecode does for the other formats, as far as the
// standard library allows: it cannot decode WebP. It accepts only a file with
// every part that a still image needs (RFC 9649), each one complete. Damage
// inside the compressed data does not show.
func checkWebP(data []byte) (reason string) {
	chunks, ok := webpChunks(data)
	if !ok || len(chunks) == 0 {
		return ReasonUnsupportedImage
	}
	var width, height int
	if first := chunks[0]; first.name == "VP8X" {
		width, height, ok = extendedSize(first.content, chunks[1:])
	} else {
		width, height, ok = bitstreamSize(first)
		ok = ok && len(chunks) == 1
	}
	if !ok {
		return ReasonUnsupportedImage
	}
	if tooManyPixels(width, height) {
		return ReasonTooManyPixels
	}
	return ""
}

// webpChunks splits a file into its chunks: a name, the size of the content, the
// content, and a zero when that size is odd. It is not ok unless the sizes
// match the file exactly.
func webpChunks(data []byte) (chunks []webpChunk, ok bool) {
	const fileHeader, header = 12, 8
	if len(data) < fileHeader || string(data[:4]) != "RIFF" || string(data[8:fileHeader]) != "WEBP" ||
		uint64(binary.LittleEndian.Uint32(data[4:])) != uint64(len(data)-8) {
		return nil, false
	}
	for rest := data[fileHeader:]; len(rest) > 0; {
		if len(rest) < header {
			return nil, false
		}
		name, body := string(rest[:4]), rest[header:]
		size := uint64(binary.LittleEndian.Uint32(rest[4:]))
		padded := size + size%2
		if padded > uint64(len(body)) || padded > size && body[size] != 0 {
			return nil, false
		}
		chunks = append(chunks, webpChunk{name, body[:size]})
		rest = body[padded:]
	}
	return chunks, true
}

// extendedSize reads the size of a still image from the chunks after VP8X. It is
// not ok when a part of the image is missing, repeated or in the wrong place, or
// with an unknown feature or a part of an animation: browsers do not open those.
// Other chunks are ignored, as the RFC asks.
func extendedSize(vp8x []byte, chunks []webpChunk) (width, height int, ok bool) {
	image := slices.IndexFunc(chunks, func(c webpChunk) bool { return c.name == "VP8 " || c.name == "VP8L" })
	if len(vp8x) != 10 || image < 0 {
		return 0, 0, false
	}
	width, height, ok = bitstreamSize(chunks[image])
	if !ok || width != 1+uint24(vp8x[4:]) || height != 1+uint24(vp8x[7:]) {
		return 0, 0, false
	}

	// The transparency of a lossy image comes just before it. A lossless image
	// has its own.
	lossy := chunks[image].name == "VP8 "
	hasAlpha := lossy && image > 0 && chunks[image-1].name == "ALPH"
	before, after := chunks[:image], chunks[image+1:]
	if hasAlpha {
		if !completeAlpha(chunks[image-1].content, width*height) {
			return 0, 0, false
		}
		before = chunks[:image-1]
	}

	anywhere := func(names ...string) bool { return hasChunk(before, names...) || hasChunk(after, names...) }
	missing := func(feature byte, found bool) bool { return vp8x[0]&feature != 0 && !found }
	ok = vp8x[0]&^(webpXMP|webpEXIF|webpAlpha|webpICC) == 0 &&
		!missing(webpICC, hasChunk(before, "ICCP")) &&
		!missing(webpAlpha, hasAlpha || !lossy) &&
		!missing(webpEXIF, anywhere("EXIF")) &&
		!missing(webpXMP, anywhere("XMP ")) &&
		!anywhere("VP8X", "ANIM", "ANMF", "ALPH", "VP8 ", "VP8L")
	return width, height, ok
}

func hasChunk(chunks []webpChunk, names ...string) bool {
	return slices.ContainsFunc(chunks, func(c webpChunk) bool { return slices.Contains(names, c.name) })
}

// bitstreamSize reads the header of an image, lossy (VP8, RFC 6386) or lossless
// (VP8L). It is not ok when no compressed data follows the header.
func bitstreamSize(chunk webpChunk) (width, height int, ok bool) {
	const sizeMask = 1<<14 - 1
	b := chunk.content
	switch {
	case chunk.name == "VP8 " && len(b) > 10 && string(b[3:6]) == "\x9d\x01\x2a":
		tag := uint24(b)
		stillImage := tag&1 == 0 && tag>>1&7 <= 3 && tag>>4&1 == 1 // key frame, known profile, visible
		firstPart := tag >> 5                                      // the rest of the image follows it
		width = int(binary.LittleEndian.Uint16(b[6:])) & sizeMask
		height = int(binary.LittleEndian.Uint16(b[8:])) & sizeMask
		return width, height, stillImage && firstPart > 0 && 10+firstPart < len(b) && width > 0 && height > 0
	case chunk.name == "VP8L" && len(b) > 5 && b[0] == 0x2f:
		bits := binary.LittleEndian.Uint32(b[1:])
		version := bits >> 29
		return 1 + int(bits&sizeMask), 1 + int(bits>>14&sizeMask), version == 0
	}
	return 0, 0, false
}

// completeAlpha checks the transparency of a lossy image: a header and one byte
// for each pixel, or compressed data.
func completeAlpha(alpha []byte, pixels int) bool {
	if len(alpha) < 2 {
		return false
	}
	const uncompressed, lossless = 0, 1
	compression := alpha[0] & 3
	return compression == lossless || compression == uncompressed && len(alpha)-1 >= pixels
}

func uint24(b []byte) int {
	return int(b[0]) | int(b[1])<<8 | int(b[2])<<16
}
