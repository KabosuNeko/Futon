package imgrender

import (
	"image"
	"os"
	"strings"
)

type RenderedImage struct {
	EscapeSequence string
	WidthPx        int
	HeightPx       int
}

type Renderer interface {
	RenderInBox(imgData []byte, cols, rows int) (RenderedImage, error)
	RenderImage(img image.Image) (RenderedImage, error)
}

// New picks the renderer: FUTON_RENDERER=kitty|sixel overrides detection;
// Kitty for terminals known to implement its graphics protocol (kitty,
// Ghostty, WezTerm, kwi, Warp), since it is faster; Sixel otherwise.
func New() Renderer {
	term := os.Getenv("TERM")

	switch os.Getenv("FUTON_RENDERER") {
	case "kitty":
		return kittyRenderer{}
	case "sixel":
		return sixelRenderer{}
	}

	// tmux and zellij pass Sixel through but not Kitty graphics, and keep the
	// outer terminal's KITTY_WINDOW_ID (zellij even its TERM). TMUX also leaks
	// into a terminal window opened from a pane, so tmux needs its own TERM.
	inTmux := os.Getenv("TMUX") != "" && (strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen"))
	if inTmux || os.Getenv("ZELLIJ") != "" {
		return sixelRenderer{}
	}
	if term == "xterm-kitty" || os.Getenv("KITTY_WINDOW_ID") != "" {
		return kittyRenderer{}
	}
	// Ghostty, kwi (built on libghostty) and Warp have no Sixel at all;
	// WezTerm has both and Kitty is faster.
	switch os.Getenv("TERM_PROGRAM") {
	case "ghostty", "WezTerm", "kwi", "WarpTerminal":
		return kittyRenderer{}
	}
	if term == "xterm-ghostty" {
		return kittyRenderer{}
	}

	return sixelRenderer{}
}
