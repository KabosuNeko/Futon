package imgrender

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/png"
	"strings"
)

const kittyChunkSize = 2048

const (
	kittyEsc   = "\x1b"
	kittyST    = kittyEsc + "\\"
	kittyStart = kittyEsc + "_G"
)

type kittyRenderer struct{}

// kittyDeleteAll removes every image, kept data included.
const kittyDeleteAll = kittyStart + "a=d,d=A,q=2" + kittyST + kittyStart + "a=d,d=a,q=2" + kittyST

func (kittyRenderer) Clear() string { return kittyDeleteAll }

func (r kittyRenderer) RenderInBox(imgData []byte, cols, rows int) (RenderedImage, error) {
	img, err := decodeAndScaleInBox(imgData, cols, rows)
	if err != nil {
		return RenderedImage{}, err
	}
	return r.RenderImage(img)
}

func (r kittyRenderer) RenderImage(img image.Image) (RenderedImage, error) {
	b64, err := encodeKitty(img)
	if err != nil {
		return RenderedImage{}, err
	}
	b := img.Bounds()
	return RenderedImage{
		EscapeSequence: r.chunkedPayload(b.Dx(), b.Dy(), b64),
		WidthPx:        b.Dx(),
		HeightPx:       b.Dy(),
	}, nil
}

// grayTolerance is how far apart the channels of a gray pixel may be: JPEG
// and scaling tint black-and-white pages slightly.
const grayTolerance = 8

// toGray converts an opaque image without color. A color page is given up on
// at its first colored pixel.
func toGray(img *image.RGBA) (*image.Gray, bool) {
	b := img.Bounds()
	gray := image.NewGray(b)
	for y := range b.Dy() {
		row := img.Pix[y*img.Stride:][:4*b.Dx()]
		out := gray.Pix[y*gray.Stride:]
		for x := range b.Dx() {
			r, g, bl, a := int(row[4*x]), int(row[4*x+1]), int(row[4*x+2]), row[4*x+3]
			if a != 255 || max(r, g, bl)-min(r, g, bl) > grayTolerance {
				return nil, false
			}
			out[x] = row[4*x+1]
		}
	}
	return gray, true
}

// encodeKitty returns img as base64 PNG data.
func encodeKitty(img image.Image) (string, error) {
	if rgba, ok := img.(*image.RGBA); ok {
		if g, ok := toGray(rgba); ok {
			img = g
		}
	}
	// Speed over size: the PNG only crosses the local terminal connection,
	// and encoding happens on every page flip.
	var pngBuf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&pngBuf, img); err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(pngBuf.Bytes()), nil
}

func (r kittyRenderer) chunkedPayload(w, h int, b64 string) string {
	return strings.Join(kittyChunks(fmt.Sprintf("a=T,f=100,i=1,C=1,q=2,s=%d,v=%d", w, h), 1, b64), "")
}

// kittyChunks splits a transfer into commands; the first one carries control.
func kittyChunks(control string, id int, b64 string) []string {
	chunks := splitChunks(b64, kittyChunkSize)
	for i, data := range chunks {
		more := 1
		if i == len(chunks)-1 {
			more = 0
		}
		if i > 0 {
			control = fmt.Sprintf("i=%d,q=2", id)
		}
		chunks[i] = fmt.Sprintf("%s%s,m=%d;%s%s", kittyStart, control, more, data, kittyST)
	}
	return chunks
}

func splitChunks(s string, chunkSize int) []string {
	var chunks []string
	for i := 0; i < len(s); i += chunkSize {
		chunks = append(chunks, s[i:min(i+chunkSize, len(s))])
	}
	return chunks
}
