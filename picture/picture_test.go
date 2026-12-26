package picture_test

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"golang.org/x/image/webp"

	"github.com/Ardiputra614/arves-go/picture"
)

// photo is a picture that does not compress to nothing: left half red.
func photo(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.NRGBA{uint8(x * y), uint8(x ^ y), uint8(x + y), 255}
			if x < w/2 {
				c = color.NRGBA{220, 20, 20, 255}
			}
			m.SetNRGBA(x, y, c)
		}
	}
	return m
}

func jpegBytes(t *testing.T, m image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, m, &jpeg.Options{Quality: 98}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func shrunk(t *testing.T, data []byte, opt picture.Options) image.Image {
	t.Helper()
	out, ok, err := picture.Shrink(data, opt)
	if err != nil || !ok {
		t.Fatalf("Shrink: ok=%v err=%v", ok, err)
	}
	m, err := webp.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestShrinkFitsTheBoxAndNeverEnlarges(t *testing.T) {
	data := jpegBytes(t, photo(800, 600))
	if got := shrunk(t, data, picture.Options{MaxWidth: 400, MaxHeight: 400}).Bounds().Size(); got != image.Pt(400, 300) {
		t.Fatal("size", got)
	}
	if got := shrunk(t, data, picture.Options{MaxWidth: 2000}).Bounds().Size(); got != image.Pt(800, 600) {
		t.Fatal("enlarged to", got)
	}
}

func TestShrinkTurnsCameraPhotosUpright(t *testing.T) {
	// EXIF orientation 6: stored lying down, red half belongs on top.
	exif := []byte{'E', 'x', 'i', 'f', 0, 0, 'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 6, 0, 0, 0, 0, 0, 0}
	raw := jpegBytes(t, photo(80, 40))
	data := append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0, 0}, exif...)
	binary.BigEndian.PutUint16(data[4:], uint16(len(exif)+2))
	data = append(data, raw[2:]...)
	m := shrunk(t, data, picture.Options{MaxWidth: 20})
	if got := m.Bounds().Size(); got != image.Pt(20, 40) {
		t.Fatal("size", got)
	}
	r, g, _, _ := m.At(10, 5).RGBA()
	if r>>8 < 150 || g>>8 > 90 {
		t.Fatal("red is not on top", r>>8, g>>8)
	}
}

func TestShrinkKeepsTransparency(t *testing.T) {
	m := photo(200, 200)
	for x := 0; x < 100; x++ {
		for y := 0; y < 200; y++ {
			m.SetNRGBA(x, y, color.NRGBA{})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, m); err != nil {
		t.Fatal(err)
	}
	got := shrunk(t, b.Bytes(), picture.Options{MaxWidth: 100})
	if _, _, _, a := got.At(10, 50).RGBA(); a != 0 {
		t.Fatal("not transparent", a)
	}
}

func TestShrinkKeepsOtherFiles(t *testing.T) {
	var g bytes.Buffer
	if err := gif.Encode(&g, photo(10, 10), nil); err != nil {
		t.Fatal(err)
	}
	for _, data := range [][]byte{g.Bytes(), []byte(`<svg xmlns="http://www.w3.org/2000/svg"></svg>`), []byte("teks")} {
		if _, ok, err := picture.Shrink(data, picture.Options{MaxWidth: 5}); ok || err != nil {
			t.Fatalf("%q: ok=%v err=%v", data[:4], ok, err)
		}
	}
	// A broken picture is an error, not a silent keep.
	if _, _, err := picture.Shrink([]byte("\x89PNG\r\n\x1a\nrusak"), picture.Options{}); err == nil {
		t.Fatal("broken PNG accepted")
	}
}
