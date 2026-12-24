package imgrender

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi/kitty"
)

func setTerminal(t *testing.T, env map[string]string) {
	t.Helper()
	for _, k := range []string{"FUTON_RENDERER", "KITTY_WINDOW_ID", "TERM_PROGRAM", "TMUX", "TMUX_PANE", "ZELLIJ", "TERM"} {
		t.Setenv(k, env[k])
	}
}

func TestDetect(t *testing.T) {
	tmux := map[string]string{"TERM": "tmux-256color", "TMUX": "/tmp/x,1,0"}
	xterm := map[string]string{"TERM": "xterm-256color"}
	tests := []struct {
		name       string
		env        map[string]string
		protocol   tea.ImageProtocol
		kittyReply bool
		tmux       [2]string
		want       Renderer
	}{
		{"ghostty over ssh", xterm, tea.ImageProtocolKitty, true, [2]string{}, kittyRenderer{}},
		{"sixel terminal", xterm, tea.ImageProtocolSixel, false, [2]string{}, sixelRenderer{}},
		{"konsole knows both", xterm, tea.ImageProtocolSixel, true, [2]string{}, sixelRenderer{}},
		{"iTerm2", xterm, tea.ImageProtocolITerm2, false, [2]string{}, sixelRenderer{}},
		{"only kitty, unknown name", xterm, tea.ImageProtocolHalfBlocks, true, [2]string{}, kittyRenderer{}},
		{"alacritty", xterm, tea.ImageProtocolHalfBlocks, false, [2]string{}, None{reasonNoProtocol}},
		{"known terminal that did not answer", map[string]string{"TERM": "xterm-kitty"}, tea.ImageProtocolHalfBlocks, false, [2]string{}, kittyRenderer{}},
		{"override", map[string]string{"TERM": "xterm", "FUTON_RENDERER": "sixel"}, tea.ImageProtocolKitty, true, [2]string{}, sixelRenderer{}},
		{"zellij", map[string]string{"TERM": "xterm-kitty", "ZELLIJ": "0"}, tea.ImageProtocolHalfBlocks, false, [2]string{}, sixelRenderer{}},
		{"tmux in kitty", tmux, tea.ImageProtocolKitty, true, [2]string{}, newTmuxRenderer()},
		{"tmux in foot, passthrough off", tmux, tea.ImageProtocolHalfBlocks, false, [2]string{"RGB,sixel,title", "off"}, sixelRenderer{}},
		{"tmux in kitty, passthrough off", tmux, tea.ImageProtocolHalfBlocks, false, [2]string{"RGB,title", "off"}, None{reasonPassthrough}},
		{"tmux in alacritty", tmux, tea.ImageProtocolHalfBlocks, false, [2]string{"RGB", "on"}, None{reasonNoProtocol}},
		{"tmux in warp has no placeholders", tmux, tea.ImageProtocolHalfBlocks, true, [2]string{"RGB", "on"}, None{reasonNoProtocol}},
	}
	ask := askTmux
	defer func() { askTmux = ask }()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			setTerminal(t, tt.env)
			askTmux = func() (string, string) { return tt.tmux[0], tt.tmux[1] }
			if got := Detect(tt.protocol, tt.kittyReply); got != tt.want {
				t.Errorf("Detect = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestCanAskNotWithLeakedTmux(t *testing.T) {
	setTerminal(t, map[string]string{"TERM": "xterm-256color", "TMUX": "/tmp/x,1,0"})
	if CanAsk() {
		t.Error("a window that only inherited TMUX must not be asked through tmux")
	}
	setTerminal(t, map[string]string{"TERM": "tmux-256color", "TMUX": "/tmp/x,1,0"})
	if !CanAsk() {
		t.Error("tmux itself can be asked")
	}
}

func TestTmuxImageUsesPassthroughAndPlaceholders(t *testing.T) {
	r := tmuxRenderer{id: 42}
	cellW, cellH := CellSize()
	img := image.NewRGBA(image.Rect(0, 0, 3*cellW-1, 2*cellH))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * i >> 3) // does not compress: several chunks
	}
	out, err := r.RenderImage(img)
	if err != nil {
		t.Fatal(err)
	}
	seq := out.EscapeSequence
	if !strings.HasPrefix(seq, "\x1bPtmux;\x1b\x1b_Ga=T,U=1,f=100,i=42,q=2,c=3,r=2,m=") {
		t.Errorf("start = %q", seq[:min(80, len(seq))])
	}
	if raw := strings.Count(seq, "\x1b_G"); raw != strings.Count(seq, "\x1b\x1b_G") {
		t.Error("a graphics command is sent outside passthrough")
	}
	cell := func(row, col int) string {
		return string([]rune{kitty.Placeholder, kitty.Diacritic(row), kitty.Diacritic(col)})
	}
	want := "\x1b[38;5;42m" + cell(0, 0) + cell(0, 1) + cell(0, 2) + "\x1b[3D\x1b[B" + cell(1, 0) + cell(1, 1) + cell(1, 2) + "\x1b[39m"
	if !strings.HasSuffix(seq, want) {
		t.Errorf("placeholders missing or wrong in %q", seq[max(0, len(seq)-200):])
	}
	if r.Clear() != "\x1bPtmux;\x1b\x1b_Ga=d,d=I,i=42,q=2\x1b\x1b\\\x1b\\" {
		t.Errorf("Clear = %q, want only image 42 deleted", r.Clear())
	}
}

func TestReportedCellSizeIsUsedWithoutPixelSize(t *testing.T) {
	if ts, err := GetTerminalSize(); err == nil && ts.PxW > 0 {
		t.Skip("this terminal reports its pixel size")
	}
	defer reportedCell.Store(nil)
	SetCellSize(11, 23)
	SetCellSize(0, 0) // no answer
	if w, h := CellSize(); w != 11 || h != 23 {
		t.Errorf("cell = %dx%d, want 11x23", w, h)
	}
}

func TestToGray(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for i := range 16 {
		v := uint8(i * 16)
		img.Set(i%4, i/4, color.RGBA{v, v + 5, v, 255}) // tinted by JPEG
	}
	g, ok := toGray(img)
	if !ok || g.GrayAt(1, 2).Y != 9*16+5 {
		t.Fatalf("a tinted gray page is not gray: %v", ok)
	}
	img.Set(3, 3, color.RGBA{200, 180, 180, 255})
	if _, ok := toGray(img); ok {
		t.Error("a page with color was made gray")
	}
	img.Set(3, 3, color.RGBA{0, 0, 0, 0})
	if _, ok := toGray(img); ok {
		t.Error("transparency was dropped")
	}
}

// mangaPage is a black-and-white page the way the app gets one: drawn at print
// size, saved as JPEG, then decoded and scaled to the terminal.
func mangaPage(tb testing.TB, accent color.Color) image.Image {
	tb.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1080, 1536))
	for y := range 1536 {
		for x := range 1080 {
			v := uint8(255)
			px, py := x%540, y%512
			switch {
			case px < 6 || py < 6: // panel borders
				v = 0
			case (px-270)*(px-270)+(py-256)*(py-256) < 90*90: // dark hair
				v = uint8(px % 40)
			case px > 380 && (x%6-3)*(x%6-3)+(y%6-3)*(y%6-3) < 4: // screentone
				v = 60
			case px < 160 && py < 200 && py%22 < 14 && (px*7+py*3)%11 < 4: // lettering
				v = 0
			}
			img.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	if accent != nil {
		for i := range 40 * 40 {
			img.Set(1030+i%40, 1486+i/40, accent)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		tb.Fatal(err)
	}
	decoded, err := decode(buf.Bytes())
	if err != nil {
		tb.Fatal(err)
	}
	return scaleImageInBox(decoded, TerminalSize{Cols: 200, Rows: 50, PxW: 1920, PxH: 1050}, 0, 0)
}

func BenchmarkKittyGrayPage(b *testing.B) {
	img := mangaPage(b, nil)
	var size int
	for b.Loop() {
		out, err := kittyRenderer{}.RenderImage(img)
		if err != nil {
			b.Fatal(err)
		}
		size = len(out.EscapeSequence)
	}
	b.ReportMetric(float64(size)/1024, "KB/page")
}

func BenchmarkKittyColorPage(b *testing.B) {
	img := mangaPage(b, color.RGBA{255, 0, 0, 255}) // only at the bottom: the longest check
	for b.Loop() {
		if _, err := (kittyRenderer{}).RenderImage(img); err != nil {
			b.Fatal(err)
		}
	}
}

func TestNoneSaysWhyWithoutDecoding(t *testing.T) {
	if _, err := RenderInBox(None{"no images"}, []byte("not an image"), 0, 0); err == nil || err.Error() != "no images" {
		t.Errorf("err = %v, want the reason", err)
	}
}
