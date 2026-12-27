// Package picture makes uploaded images light for phones: it fits them inside a
// box, turns camera photos upright and saves them as WebP. It is pure Go, so the
// app stays one static binary.
package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"net/http"

	"github.com/deepteams/webp"
	"golang.org/x/image/draw"
	xwebp "golang.org/x/image/webp"
)

// Options says how small a picture has to become.
type Options struct {
	// MaxWidth and MaxHeight are the box the picture has to fit in; 0 means no
	// limit. A picture is never enlarged. About twice the size on screen stays
	// sharp on phones.
	MaxWidth, MaxHeight int
	Quality             int // WebP quality 1-100; default 82
}

// MaxPixels limits what is opened, because a small file can hold a huge picture.
const MaxPixels = 40_000_000

// ErrTooBig is returned for pictures over MaxPixels.
var ErrTooBig = errors.New("picture: more than 40 megapixels")

// Shrink returns data as a lighter WebP. ok is false when the original should be
// kept: it is not a still JPEG, PNG or WebP, or WebP would not be smaller.
func Shrink(data []byte, opt Options) (out []byte, ok bool, err error) {
	var decode func(io.Reader) (image.Image, error)
	var config func(io.Reader) (image.Config, error)
	turn := 1
	switch http.DetectContentType(data) {
	case "image/jpeg":
		decode, config, turn = jpeg.Decode, jpeg.DecodeConfig, orientation(data)
	case "image/png":
		if animatedPNG(data) {
			return nil, false, nil
		}
		decode, config = png.Decode, png.DecodeConfig
	case "image/webp":
		if animatedWebP(data) {
			return nil, false, nil
		}
		decode, config = xwebp.Decode, xwebp.DecodeConfig
	default:
		return nil, false, nil
	}
	cfg, err := config(bytes.NewReader(data))
	if err != nil {
		return nil, false, fmt.Errorf("picture: %w", err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, false, ErrTooBig
	}
	src, err := decode(bytes.NewReader(data))
	if err != nil {
		return nil, false, fmt.Errorf("picture: %w", err)
	}

	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	w, h := sw, sh // size once upright
	if turn >= 5 {
		w, h = sh, sw
	}
	scale := 1.0
	if opt.MaxWidth > 0 && w > opt.MaxWidth {
		scale = float64(opt.MaxWidth) / float64(w)
	}
	if opt.MaxHeight > 0 && float64(h)*scale > float64(opt.MaxHeight) {
		scale = float64(opt.MaxHeight) / float64(h)
	}
	size := func(n int) int { return max(1, int(math.Round(float64(n)*scale))) }
	dst := image.NewNRGBA(image.Rect(0, 0, size(sw), size(sh)))
	if scale < 1 {
		draw.CatmullRom.Scale(dst, dst.Rect, src, src.Bounds(), draw.Src, nil)
	} else {
		draw.Draw(dst, dst.Rect, src, src.Bounds().Min, draw.Src)
	}

	enc := webp.DefaultOptions()
	enc.Quality = 82
	if opt.Quality > 0 {
		enc.Quality = float32(opt.Quality)
	}
	enc.UseSharpYUV = true // keeps coloured text and edges crisp
	var b bytes.Buffer
	if err := webp.Encode(&b, upright(dst, turn), enc); err != nil {
		return nil, false, fmt.Errorf("picture: %w", err)
	}
	if scale == 1 && b.Len() >= len(data) {
		return nil, false, nil
	}
	return b.Bytes(), true, nil
}

// upright applies an EXIF orientation (1-8).
func upright(src *image.NRGBA, turn int) *image.NRGBA {
	if turn < 2 || turn > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if turn >= 5 {
		dw, dh = h, w
	}
	dst := image.NewNRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			var sx, sy int
			switch turn {
			case 2:
				sx, sy = w-1-x, y
			case 3:
				sx, sy = w-1-x, h-1-y
			case 4:
				sx, sy = x, h-1-y
			case 5:
				sx, sy = y, x
			case 6:
				sx, sy = y, h-1-x
			case 7:
				sx, sy = w-1-y, h-1-x
			case 8:
				sx, sy = w-1-y, x
			}
			dst.SetNRGBA(x, y, src.NRGBAAt(sx, sy))
		}
	}
	return dst
}

// orientation reads the EXIF orientation of a JPEG, 1 when there is none.
func orientation(data []byte) int {
	for i := 2; i+4 <= len(data) && data[i] == 0xFF; {
		marker, n := data[i+1], int(binary.BigEndian.Uint16(data[i+2:]))
		if marker == 0xDA || n < 2 || i+2+n > len(data) { // picture data starts
			break
		}
		seg := data[i+4 : i+2+n]
		i += 2 + n
		if marker != 0xE1 || len(seg) < 14 || string(seg[:6]) != "Exif\x00\x00" {
			continue
		}
		tiff := seg[6:]
		var order binary.ByteOrder = binary.BigEndian
		if tiff[0] == 'I' {
			order = binary.LittleEndian
		}
		ifd := int(order.Uint32(tiff[4:]))
		if ifd < 0 || ifd+2 > len(tiff) {
			break
		}
		for e, k := ifd+2, int(order.Uint16(tiff[ifd:])); k > 0 && e+12 <= len(tiff); e, k = e+12, k-1 {
			if order.Uint16(tiff[e:]) == 0x0112 {
				if v := int(order.Uint16(tiff[e+8:])); v >= 1 && v <= 8 {
					return v
				}
				return 1
			}
		}
		break
	}
	return 1
}

// animatedPNG looks for the APNG control chunk before the image data.
func animatedPNG(data []byte) bool {
	for i := 8; i+8 <= len(data); {
		n := int(binary.BigEndian.Uint32(data[i:]))
		switch string(data[i+4 : i+8]) {
		case "acTL":
			return true
		case "IDAT":
			return false
		}
		if n < 0 || n > len(data) {
			return false
		}
		i += 12 + n
	}
	return false
}

func animatedWebP(data []byte) bool {
	return len(data) > 21 && string(data[12:16]) == "VP8X" && data[20]&0x02 != 0
}
