package imgrender

import (
	"fmt"
	"image"
	"os"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"
)

// tmuxRenderer draws Kitty images inside tmux. The image goes to the outer
// terminal through passthrough; what tmux sees are placeholder characters,
// which the terminal replaces with the image wherever tmux puts them.
type tmuxRenderer struct{ id int }

// newTmuxRenderer uses an image ID of its own, since other panes share the
// terminal. The ID is also the placeholders' color, one of the 240 that tmux
// passes on unchanged without true color.
//
// shortcut: two Futon panes get the same ID once in 240, and then show each
// other's page; use true color IDs if that is ever reported.
func newTmuxRenderer() tmuxRenderer { return tmuxRenderer{id: 16 + os.Getpid()%240} }

func (r tmuxRenderer) RenderInBox(imgData []byte, cols, rows int) (RenderedImage, error) {
	img, err := decodeAndScaleInBox(imgData, cols, rows)
	if err != nil {
		return RenderedImage{}, err
	}
	return r.RenderImage(img)
}

func (r tmuxRenderer) RenderImage(img image.Image) (RenderedImage, error) {
	b64, err := encodeKitty(img)
	if err != nil {
		return RenderedImage{}, err
	}
	b := img.Bounds()
	cellW, cellH := CellSize()
	cols, rows := (b.Dx()+cellW-1)/cellW, (b.Dy()+cellH-1)/cellH

	var sb strings.Builder
	for _, chunk := range kittyChunks(fmt.Sprintf("a=T,U=1,f=100,i=%d,q=2,c=%d,r=%d", r.id, cols, rows), r.id, b64) {
		sb.WriteString(ansi.TmuxPassthrough(chunk))
	}
	sb.WriteString(r.placeholders(cols, rows))
	return RenderedImage{EscapeSequence: sb.String(), WidthPx: b.Dx(), HeightPx: b.Dy()}, nil
}

// maxPlaceholder is how many rows and columns have a diacritic.
const maxPlaceholder = 297

// placeholders fills the image's cells, from the cursor down.
func (r tmuxRenderer) placeholders(cols, rows int) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "\x1b[38;5;%dm", r.id)
	for row := range min(rows, maxPlaceholder) {
		if row > 0 {
			fmt.Fprintf(&sb, "\x1b[%dD\x1b[B", cols)
		}
		for col := range cols {
			sb.WriteRune(kitty.Placeholder)
			sb.WriteRune(kitty.Diacritic(row))
			if col < maxPlaceholder { // past that, a cell follows the one on its left
				sb.WriteRune(kitty.Diacritic(col))
			}
		}
	}
	sb.WriteString("\x1b[39m")
	return sb.String()
}

func (r tmuxRenderer) Clear() string {
	return ansi.TmuxPassthrough(fmt.Sprintf("%sa=d,d=I,i=%d,q=2%s", kittyStart, r.id, kittyST))
}
