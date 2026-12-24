package imgrender

import (
	"bytes"
	"image"

	"github.com/mattn/go-sixel"
)

type sixelRenderer struct{}

// Clear also removes Kitty images: FUTON_RENDERER=sixel may follow another
// program's. tmux would take the command for a pane title.
func (sixelRenderer) Clear() string {
	if inTmux() {
		return ""
	}
	return kittyDeleteAll
}

func (s sixelRenderer) RenderImage(img image.Image) (RenderedImage, error) {
	var buf bytes.Buffer
	if err := sixel.NewEncoder(&buf).Encode(img); err != nil {
		return RenderedImage{}, err
	}

	bounds := img.Bounds()
	return RenderedImage{
		EscapeSequence: buf.String(),
		WidthPx:        bounds.Dx(),
		HeightPx:       bounds.Dy(),
	}, nil
}
