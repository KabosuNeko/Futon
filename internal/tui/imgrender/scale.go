package imgrender

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"sync/atomic"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

// maxPixels bounds a decoded image. Decoders allocate the full image from the
// header, so a few-MB PNG can claim 30000x30000 (3.6 GB); real webtoon strips
// stay under 20 megapixels.
const maxPixels = 50_000_000

// decode rejects images too large to hold in memory before decoding them.
func decode(imgData []byte) (image.Image, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(imgData))
	if err != nil {
		return nil, err
	}
	if int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, fmt.Errorf("ảnh quá lớn (%dx%d)", cfg.Width, cfg.Height)
	}
	img, _, err := image.Decode(bytes.NewReader(imgData))
	return img, err
}

func decodeAndScaleInBox(imgData []byte, targetCols, targetRows int) (image.Image, error) {
	img, err := decode(imgData)
	if err != nil {
		return nil, err
	}

	return scaleImageInBox(img, currentTerminal(), targetCols, targetRows), nil
}

func scaleImageInBox(img image.Image, ts TerminalSize, targetCols, targetRows int) image.Image {
	if targetCols <= 0 {
		targetCols = ts.Cols
	}
	if targetRows <= 0 {
		// A terminal with one row would otherwise make maxPxH negative and
		// underflow the uint width below.
		targetRows = max(1, ts.Rows-2)
	}

	bounds := img.Bounds()
	imgW := bounds.Dx()
	imgH := bounds.Dy()
	if imgW <= 0 || imgH <= 0 {
		return img
	}

	// Use the exact pixel span of the requested cell area. Multiplying a
	// floored cell size would drop the remainder pixels and leave a thin strip
	// at the bottom when the image should fill the terminal.
	maxPxW := targetCols * ts.PxW / ts.Cols
	maxPxH := targetRows * ts.PxH / ts.Rows

	targetW := maxPxW
	targetH := targetW * imgH / imgW
	if targetH > maxPxH {
		targetH = maxPxH
		targetW = targetH * imgW / imgH
	}
	targetW = max(1, targetW)
	targetH = max(1, targetH)

	// Size both dimensions explicitly: deriving the height can round down a
	// pixel, which drops a whole terminal row and leaves a gap at the bottom.
	dst := image.NewRGBA(image.Rect(0, 0, targetW, targetH))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, draw.Src, nil)
	return dst
}

func cellPixels(ts TerminalSize) (w, h int) {
	return max(1, ts.PxW/ts.Cols), max(1, ts.PxH/ts.Rows)
}

// CellSize returns the pixel size of one terminal cell.
func CellSize() (w, h int) { return cellPixels(currentTerminal()) }

// currentTerminal is the terminal size with nothing left unknown: 80x24 cells
// of 8x16 pixels where neither the system nor the terminal says.
func currentTerminal() TerminalSize {
	ts, err := GetTerminalSize()
	if err != nil || ts.Cols <= 0 || ts.Rows <= 0 {
		ts = TerminalSize{Cols: 80, Rows: 24}
	}
	if ts.PxW <= 0 || ts.PxH <= 0 {
		cell := image.Pt(8, 16)
		if p := reportedCell.Load(); p != nil {
			cell = *p
		}
		ts.PxW, ts.PxH = ts.Cols*cell.X, ts.Rows*cell.Y
	}
	return ts
}

// reportedCell is the cell size the terminal gave when asked.
var reportedCell atomic.Pointer[image.Point]

// SetCellSize records the cell size the terminal reported. It is used only
// where the system does not know the size of the window in pixels.
func SetCellSize(w, h int) {
	if w > 0 && h > 0 {
		reportedCell.Store(&image.Point{X: w, Y: h})
	}
}

// ScaleToWidth decodes imgData and scales it to the terminal width for
// webtoon reading. It
// never enlarges past the native width: a 900px strip stays 900px wide on a
// wide terminal instead of turning blurry and huge.
func ScaleToWidth(imgData []byte) (image.Image, error) {
	img, err := decode(imgData)
	if err != nil {
		return nil, err
	}
	return scaleToWidth(img, currentTerminal()), nil
}

func scaleToWidth(img image.Image, ts TerminalSize) image.Image {
	cellW, _ := cellPixels(ts)
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return img
	}
	w := min(b.Dx(), ts.Cols*cellW)
	if w == b.Dx() {
		return img // already fits: rescaling to the same size costs 4x the decode
	}
	h := max(1, w*b.Dy()/b.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Src, nil)
	return dst
}

// Window cuts the part of a scaled page that covers terminal rows
// [top, top+rows). top is clamped so the window never runs past the bottom.
// It returns the window, the clamped top, and the page height in rows.
func Window(img image.Image, top, rows int) (win image.Image, clampedTop, totalRows int) {
	_, cellH := CellSize()
	return window(img, top, rows, cellH)
}

func window(img image.Image, top, rows, cellH int) (image.Image, int, int) {
	b := img.Bounds()
	rows = max(1, rows)
	totalRows := (b.Dy() + cellH - 1) / cellH
	top = max(0, min(top, totalRows-rows))
	y0 := b.Min.Y + top*cellH
	y1 := min(b.Max.Y, y0+rows*cellH)
	// Copy into an origin-based image: encoders differ in how they treat a
	// sub-image whose bounds do not start at (0,0).
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), y1-y0))
	draw.Draw(dst, dst.Bounds(), img, image.Pt(b.Min.X, y0), draw.Src)
	return dst, top, totalRows
}
