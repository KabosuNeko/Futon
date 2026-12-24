package imgrender

import (
	"context"
	"errors"
	"image"
	"os"
	"os/exec"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

type RenderedImage struct {
	EscapeSequence string
	WidthPx        int
	HeightPx       int
}

type Renderer interface {
	RenderImage(img image.Image) (RenderedImage, error)
	// Clear removes the images this renderer put on the terminal, other than
	// those that go away when their cells are erased.
	Clear() string
}

// None is the renderer of a terminal that cannot show images. Reason tells
// the user why.
type None struct{ Reason string }

func (n None) RenderImage(image.Image) (RenderedImage, error) {
	return RenderedImage{}, errors.New(n.Reason)
}

func (None) Clear() string { return "" }

// RenderInBox decodes imgData and renders it to fit cols x rows cells; 0 means
// the size of the terminal.
func RenderInBox(r Renderer, imgData []byte, cols, rows int) (RenderedImage, error) {
	if _, none := r.(None); none {
		return r.RenderImage(nil) // fails: do not decode for nothing
	}
	img, err := decodeAndScaleInBox(imgData, cols, rows)
	if err != nil {
		return RenderedImage{}, err
	}
	return r.RenderImage(img)
}

const (
	reasonNoProtocol  = "Terminal này không hiện được ảnh (không có Kitty hay Sixel)."
	reasonPassthrough = "tmux đang chặn ảnh: chạy `tmux set -g allow-passthrough on` rồi mở lại Futon."
)

// New picks a renderer from the environment alone; Detect improves on it once
// the terminal has answered. FUTON_RENDERER=kitty|sixel overrides both; Kitty
// for terminals known to implement its graphics protocol (kitty, Ghostty,
// WezTerm, kwi, Warp), since it is faster; Sixel otherwise.
func New() Renderer {
	term := os.Getenv("TERM")

	switch os.Getenv("FUTON_RENDERER") {
	case "kitty":
		if inTmux() {
			return newTmuxRenderer()
		}
		return kittyRenderer{}
	case "sixel":
		return sixelRenderer{}
	}

	// tmux and zellij draw Sixel but not Kitty graphics themselves, and keep
	// the outer terminal's KITTY_WINDOW_ID (zellij even its TERM).
	if inTmux() || os.Getenv("ZELLIJ") != "" {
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

// inTmux needs tmux's own TERM as well: TMUX leaks into a terminal window
// opened from a pane.
func inTmux() bool {
	term := os.Getenv("TERM")
	return os.Getenv("TMUX") != "" && (strings.HasPrefix(term, "tmux") || strings.HasPrefix(term, "screen"))
}

// CanAsk reports whether the terminal can be asked what it draws. With a
// leaked TMUX, Bubble Tea would talk to a tmux that is not there.
func CanAsk() bool { return os.Getenv("TMUX") == "" || inTmux() }

// Detect picks the renderer from the terminal's answers: the protocol Bubble
// Tea chose, and whether the terminal said it knows Kitty graphics, which
// Bubble Tea ignores in terminals without Unicode placeholders. It may ask
// tmux, so it must not run in Update.
func Detect(protocol tea.ImageProtocol, kittyReply bool) Renderer {
	first := New()
	_, knownKitty := first.(kittyRenderer)
	if os.Getenv("FUTON_RENDERER") == "kitty" || os.Getenv("FUTON_RENDERER") == "sixel" || knownKitty {
		return first
	}
	switch protocol {
	case tea.ImageProtocolKitty:
		if inTmux() {
			return newTmuxRenderer()
		}
		return kittyRenderer{}
	case tea.ImageProtocolSixel, tea.ImageProtocolITerm2:
		return sixelRenderer{} // iTerm2, WezTerm and mintty have Sixel too
	}
	switch {
	case inTmux():
		// Without passthrough Bubble Tea cannot ask the outer terminal; tmux
		// knows whether that one has Sixel.
		features, passthrough := askTmux()
		if strings.Contains(features, "sixel") {
			return sixelRenderer{}
		}
		if passthrough == "off" {
			return None{reasonPassthrough}
		}
	case os.Getenv("ZELLIJ") != "":
		return first // it may not report the Sixel it draws
	case kittyReply:
		return kittyRenderer{}
	}
	return None{reasonNoProtocol}
}

// askTmux returns the features of the outer terminal and the value of
// allow-passthrough, empty when tmux does not say.
var askTmux = func() (features, passthrough string) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	args := []string{"display-message", "-p"}
	if pane := os.Getenv("TMUX_PANE"); pane != "" {
		args = append(args, "-t", pane)
	}
	out, err := exec.CommandContext(ctx, "tmux", append(args, "#{client_termfeatures} #{allow-passthrough}")...).Output()
	if err != nil {
		return "", ""
	}
	features, passthrough, _ = strings.Cut(strings.TrimRight(string(out), "\n"), " ")
	return features, passthrough
}
