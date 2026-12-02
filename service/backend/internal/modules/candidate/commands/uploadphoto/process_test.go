package uploadphoto

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// withSegments puts EXIF (orientation) and a comment right after the JPEG's start marker.
func withSegments(jpg []byte, orientation uint16, comment string) []byte {
	tiff := []byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0}
	entry := make([]byte, 12)
	binary.LittleEndian.PutUint16(entry[0:], 0x0112)
	binary.LittleEndian.PutUint16(entry[2:], 3)
	binary.LittleEndian.PutUint32(entry[4:], 1)
	binary.LittleEndian.PutUint16(entry[8:], orientation)
	tiff = append(append(tiff, entry...), 0, 0, 0, 0)
	exif := append([]byte("Exif\x00\x00"), tiff...)
	segment := func(marker byte, payload []byte) []byte {
		s := []byte{0xFF, marker, 0, 0}
		binary.BigEndian.PutUint16(s[2:], uint16(len(payload)+2))
		return append(s, payload...)
	}
	out := append([]byte{}, jpg[:2]...)
	out = append(out, segment(0xE1, exif)...)
	out = append(out, segment(0xFE, []byte(comment))...)
	return append(out, jpg[2:]...)
}

func TestProcessTurnsThePhotoUprightAndDropsMetadata(t *testing.T) {
	// 40×20, red in the top-left corner; orientation 6 means "turn 90° clockwise to view".
	img := image.NewRGBA(image.Rect(0, 0, 40, 20))
	for y := range 20 {
		for x := range 40 {
			img.Set(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	for y := range 6 {
		for x := range 6 {
			img.Set(x, y, color.RGBA{R: 255, A: 255})
		}
	}
	upload := withSegments(encodeJPEG(t, img), 6, "GPS 47.49 19.04 secret camera")
	if exifOrientation(upload) != 6 {
		t.Fatal("orientation not read")
	}
	p, err := Process(upload)
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 20 || p.Height != 40 {
		t.Fatalf("size %d×%d, want 20×40", p.Width, p.Height)
	}
	if bytes.Contains(p.JPEG, []byte("Exif")) || bytes.Contains(p.JPEG, []byte("secret")) {
		t.Error("metadata survived")
	}
	out, err := jpeg.Decode(bytes.NewReader(p.JPEG))
	if err != nil {
		t.Fatal(err)
	}
	if r, g, _, _ := out.At(17, 2).RGBA(); r>>8 < 200 || g>>8 > 80 {
		t.Error("the red corner is not top-right after turning clockwise")
	}
}

func TestOrientations(t *testing.T) {
	// A 3×2 image with one marked pixel at (0,0): where it ends up for each orientation.
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	src.Set(0, 0, color.RGBA{R: 255, A: 255})
	want := map[int]struct{ w, h, x, y int }{
		1: {3, 2, 0, 0}, 2: {3, 2, 2, 0}, 3: {3, 2, 2, 1}, 4: {3, 2, 0, 1},
		5: {2, 3, 0, 0}, 6: {2, 3, 1, 0}, 7: {2, 3, 1, 2}, 8: {2, 3, 0, 2},
	}
	for o, w := range want {
		got := orient(src, o)
		b := got.Bounds()
		if b.Dx() != w.w || b.Dy() != w.h {
			t.Errorf("orientation %d: %d×%d", o, b.Dx(), b.Dy())
			continue
		}
		if r, _, _, _ := got.At(w.x, w.y).RGBA(); r>>8 != 255 {
			t.Errorf("orientation %d: the marked pixel is not at (%d,%d)", o, w.x, w.y)
		}
	}
}

func TestProcessScalesDownAndKeepsSmallPhotos(t *testing.T) {
	p, err := Process(encodeJPEG(t, image.NewRGBA(image.Rect(0, 0, 1000, 500))))
	if err != nil || p.Width != 800 || p.Height != 400 {
		t.Errorf("large: %d×%d %v", p.Width, p.Height, err)
	}
	p, err = Process(encodeJPEG(t, image.NewRGBA(image.Rect(0, 0, 120, 160))))
	if err != nil || p.Width != 120 || p.Height != 160 {
		t.Errorf("small: %d×%d %v", p.Width, p.Height, err)
	}
}

// A 1×1 WebP (lossless).
const webp1x1 = "UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA=="

func TestProcessReadsEachAcceptedType(t *testing.T) {
	var pngBuf bytes.Buffer
	_ = png.Encode(&pngBuf, image.NewRGBA(image.Rect(0, 0, 4, 3)))
	webp, _ := base64.StdEncoding.DecodeString(webp1x1)
	for name, data := range map[string][]byte{
		"jpeg": encodeJPEG(t, image.NewRGBA(image.Rect(0, 0, 4, 3))),
		"png":  pngBuf.Bytes(),
		"webp": webp,
	} {
		p, err := Process(data)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if _, err := jpeg.DecodeConfig(bytes.NewReader(p.JPEG)); err != nil {
			t.Errorf("%s: the result is not a JPEG", name)
		}
	}
}

func TestProcessRefuses(t *testing.T) {
	// A PNG header claiming 10000×10000 pixels: refused before decoding.
	huge := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var buf bytes.Buffer
	_ = png.Encode(&buf, huge)
	data := buf.Bytes()
	binary.BigEndian.PutUint32(data[16:], 10000)
	binary.BigEndian.PutUint32(data[20:], 10000)
	binary.BigEndian.PutUint32(data[29:], crc32.ChecksumIEEE(data[12:29])) // the IHDR chunk's checksum
	tests := map[string]struct {
		data []byte
		want error
	}{
		"gif":       {[]byte("GIF89a\x01\x00\x01\x00"), ErrUnsupported},
		"text":      {[]byte("hello"), ErrUnsupported},
		"svg":       {[]byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), ErrUnsupported},
		"broken":    {encodeJPEG(t, image.NewRGBA(image.Rect(0, 0, 8, 8)))[:30], ErrInvalid},
		"too large": {data, ErrTooLarge},
	}
	for name, tt := range tests {
		if _, err := Process(tt.data); !errors.Is(err, tt.want) {
			t.Errorf("%s: got %v, want %v", name, err, tt.want)
		}
	}
}

func TestExifOrientationOfOddFiles(t *testing.T) {
	for name, data := range map[string][]byte{
		"empty":     nil,
		"not jpeg":  []byte("PNG"),
		"truncated": {0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF},
		"no exif":   encodeJPEG(t, image.NewRGBA(image.Rect(0, 0, 2, 2))),
	} {
		if got := exifOrientation(data); got != 1 {
			t.Errorf("%s: %d", name, got)
		}
	}
}
