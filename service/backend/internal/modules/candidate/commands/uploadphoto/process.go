package uploadphoto

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png" // decode PNG uploads
	"net/http"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decode WebP uploads
)

// Limits of an upload.
const (
	// MaxUploadBytes is the largest photo accepted (2 MiB).
	MaxUploadBytes = 2 << 20
	// MaxPixels refuses images that would take too much memory to decode.
	MaxPixels = 40_000_000
	// MaxSide is the longest side of the stored photo, in pixels.
	MaxSide = 800
	// Quality of the stored JPEG.
	Quality = 88
)

// Errors of Process.
var (
	ErrUnsupported = errors.New("not a JPEG, PNG or WebP image")
	ErrInvalid     = errors.New("the image cannot be decoded")
	ErrTooLarge    = errors.New("the image has too many pixels")
)

var accepted = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true}

// Processed is the stored form of a photo.
type Processed struct {
	JPEG          []byte
	Width, Height int
}

// Process checks an upload by its content (not by what the client claims), turns it upright
// (a JPEG's EXIF orientation), scales it down to MaxSide and re-encodes it as JPEG on white. The
// result carries no metadata of the upload: no location, no camera, no comments.
func Process(data []byte) (Processed, error) {
	if !accepted[http.DetectContentType(data)] {
		return Processed{}, ErrUnsupported
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Processed{}, ErrInvalid
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return Processed{}, ErrInvalid
	}
	if cfg.Width*cfg.Height > MaxPixels {
		return Processed{}, ErrTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Processed{}, ErrInvalid
	}
	img = scaleDown(img, MaxSide)
	if format == "jpeg" {
		img = orient(img, exifOrientation(data))
	}
	b := img.Bounds()
	// JPEG has no transparency: flatten onto white.
	flat := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(flat, flat.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, b.Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: Quality}); err != nil {
		return Processed{}, err
	}
	return Processed{JPEG: out.Bytes(), Width: b.Dx(), Height: b.Dy()}, nil
}

func scaleDown(img image.Image, maxSide int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxSide && h <= maxSide {
		return img
	}
	if w >= h {
		h = max(1, h*maxSide/w)
		w = maxSide
	} else {
		w = max(1, w*maxSide/h)
		h = maxSide
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// orient applies an EXIF orientation (1-8) so the image displays upright.
func orient(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range h {
		for x := range w {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			dst.Set(dx, dy, img.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}

// exifOrientation reads the orientation tag (0x0112) of a JPEG's EXIF block; 1 when there is
// none or it cannot be read.
func exifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xD9 || marker == 0xDA { // end of image, start of scan: no EXIF before it
			return 1
		}
		size := int(binary.BigEndian.Uint16(data[i+2 : i+4]))
		if size < 2 || i+2+size > len(data) {
			return 1
		}
		segment := data[i+4 : i+2+size]
		if marker == 0xE1 && len(segment) > 14 && string(segment[:6]) == "Exif\x00\x00" {
			return tiffOrientation(segment[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	ifd := int(order.Uint32(t[4:8]))
	if ifd < 8 || ifd+2 > len(t) {
		return 1
	}
	n := int(order.Uint16(t[ifd : ifd+2]))
	for e := range n {
		off := ifd + 2 + e*12
		if off+12 > len(t) {
			return 1
		}
		if order.Uint16(t[off:off+2]) == 0x0112 {
			if v := int(order.Uint16(t[off+8 : off+10])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}
