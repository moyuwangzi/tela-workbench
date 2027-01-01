// Package exif reads how a JPEG photo is meant to be turned. Phones store a portrait photo lying on its side
// with a tag saying how to turn it: browsers, ffmpeg and tela follow the tag, Go's image package does not.
package exif

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"image"
	"io"
	"os"
)

// Orientation is the EXIF orientation of the JPEG at path, 1 to 8; 1 (upright) for anything else.
func Orientation(path string) int {
	f, err := os.Open(path)
	if err != nil {
		return 1
	}
	defer f.Close()
	return read(bufio.NewReader(f))
}

// Sideways says whether an orientation swaps width and height.
func Sideways(o int) bool { return o >= 5 && o <= 8 }

// read walks the JPEG's segments up to the picture data, looking for the Exif one.
func read(r *bufio.Reader) int {
	var b [2]byte
	if _, err := io.ReadFull(r, b[:]); err != nil || b != [2]byte{0xFF, 0xD8} {
		return 1
	}
	for {
		if c, err := r.ReadByte(); err != nil || c != 0xFF {
			return 1
		}
		m, err := r.ReadByte()
		for err == nil && m == 0xFF { // fill bytes
			m, err = r.ReadByte()
		}
		if err != nil || m == 0xDA || m == 0xD9 { // the picture itself, or the end
			return 1
		}
		if m == 0x01 || m >= 0xD0 && m <= 0xD7 { // markers without a body
			continue
		}
		if _, err := io.ReadFull(r, b[:]); err != nil {
			return 1
		}
		n := int(binary.BigEndian.Uint16(b[:])) - 2
		if n < 0 {
			return 1
		}
		if m != 0xE1 {
			if _, err := r.Discard(n); err != nil {
				return 1
			}
			continue
		}
		seg := make([]byte, n)
		if _, err := io.ReadFull(r, seg); err != nil {
			return 1
		}
		if tiff, ok := bytes.CutPrefix(seg, []byte("Exif\x00\x00")); ok { // else XMP, which is APP1 too
			return fromTIFF(tiff)
		}
	}
}

// fromTIFF finds the orientation tag in the first directory of the Exif block.
func fromTIFF(b []byte) int {
	if len(b) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.LittleEndian
	switch string(b[:2]) {
	case "II":
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	at := uint64(order.Uint32(b[4:]))
	if at+2 > uint64(len(b)) {
		return 1
	}
	n := uint64(order.Uint16(b[at:]))
	for i := uint64(0); i < n; i++ {
		e := at + 2 + i*12
		if e+12 > uint64(len(b)) {
			return 1
		}
		if order.Uint16(b[e:]) != 0x0112 {
			continue
		}
		if v := int(order.Uint16(b[e+8:])); order.Uint16(b[e+2:]) == 3 && v >= 1 && v <= 8 {
			return v
		}
		return 1
	}
	return 1
}

// Upright turns a decoded picture the way its orientation says.
func Upright(src *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return src
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	size := image.Rect(0, 0, w, h)
	if Sideways(o) {
		size = image.Rect(0, 0, h, w)
	}
	dst := image.NewRGBA(size)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dx, dy := x, y
			switch o {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.SetRGBA(dx, dy, src.RGBAAt(src.Rect.Min.X+x, src.Rect.Min.Y+y))
		}
	}
	return dst
}
