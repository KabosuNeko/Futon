package tui

import (
	"bytes"
	"image"
	"image/png"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func TestReaderFrameRendersFooterInStepRead(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.step = stepRead
	m.total = 3
	m.currentIdx = 1
	m.width = 200 // wide enough for every hint; narrow screens drop some
	m.height = 24

	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	rendered, err := imgrender.RenderInBox(imgrender.New(), buf.Bytes(), 0, 0)
	if err != nil {
		t.Fatalf("render image: %v", err)
	}

	m.imageData = [][]byte{buf.Bytes(), buf.Bytes(), buf.Bytes()}
	m.setCached(m.currentIdx, rendered)

	// Any message triggers the frame wrapper; an unhandled key keeps state.
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	frame := collectRawPayloads(cmd)
	if frame == "" {
		t.Fatal("expected the reader frame as raw output")
	}
	if !strings.Contains(frame, "\x1b[H\x1b[2J") {
		t.Errorf("expected frame to clear the screen, got:\n%q", frame)
	}
	if !strings.Contains(frame, rendered.EscapeSequence) {
		t.Errorf("expected frame to embed the image escape sequence, got:\n%q", frame)
	}
	if !strings.Contains(frame, "Trang 2/3") {
		t.Errorf("expected footer with page info, got:\n%q", frame)
	}
	if !strings.Contains(frame, "[ctrl+d] Lưu ảnh") {
		t.Errorf("expected reader footer hint, got:\n%q", frame)
	}
	if !strings.Contains(frame, "[ctrl+e] Xuất CBZ") {
		t.Errorf("expected reader footer cbz hint, got:\n%q", frame)
	}
	if !strings.Contains(frame, "[⇧↑/⇧↓] Chap") {
		t.Errorf("expected reader footer chapter-jump hint, got:\n%q", frame)
	}
	if !strings.Contains(frame, "[←/h] [→/l] Trang") {
		t.Errorf("expected matching page arrows in reader footer, got:\n%q", frame)
	}
}

func TestReaderCtrlHTogglesFooterHints(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.step = stepRead
	m.total = 1
	m.currentIdx = 0
	m.imageData = [][]byte{{1}}
	rendered := imgrender.RenderedImage{EscapeSequence: "\x1b_Gimg\x1b\\", WidthPx: 80, HeightPx: 80}
	m.setCached(0, rendered)

	if !strings.Contains(m.frameContent(), "[esc] Thoát") {
		t.Fatal("expected footer hints while the footer is visible")
	}

	hidden, cmd := m.update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if !hidden.hideFooter {
		t.Fatal("ctrl+h did not hide the footer")
	}
	if cmd == nil {
		t.Fatal("hiding the footer must re-render the current page")
	}
	if len(hidden.imageCache) != 0 {
		t.Error("layout toggle must drop rendered pages")
	}
	if !hidden.isLoading {
		t.Error("expected the reader to show the loading state after a re-render")
	}

	hidden.setCached(0, rendered)
	hidden.isLoading = false
	frame := hidden.frameContent()
	for _, hint := range []string{"[esc] Thoát", "[ctrl+d]", "[ctrl+h]"} {
		if strings.Contains(frame, hint) {
			t.Errorf("hidden footer still contains %q", hint)
		}
	}
	if !strings.Contains(frame, rendered.EscapeSequence) {
		t.Error("image missing from the hidden-footer frame")
	}

	shown, _ := hidden.update(tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl})
	if shown.hideFooter {
		t.Fatal("second ctrl+h did not show the footer")
	}
	shown.setCached(0, rendered)
	shown.isLoading = false
	if !strings.Contains(shown.frameContent(), "[esc] Thoát") {
		t.Error("footer hints did not come back")
	}
}
