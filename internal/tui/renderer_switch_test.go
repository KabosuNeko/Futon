package tui

import (
	"errors"
	"image"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func TestTerminalAnswerReplacesTheRenderer(t *testing.T) {
	for _, k := range []string{"FUTON_RENDERER", "KITTY_WINDOW_ID", "TERM_PROGRAM", "TMUX", "ZELLIJ"} {
		t.Setenv(k, "")
	}
	t.Setenv("TERM", "xterm-256color")
	app := NewAppModel("dev")
	step := func(msg tea.Msg) tea.Cmd {
		next, cmd := app.Update(msg)
		app = next.(AppModel)
		return cmd
	}
	step(tea.WindowSizeMsg{Width: 100, Height: 30})
	answer := func(p tea.ImageProtocol) {
		step(step(tea.ImageSupportMsg{Protocol: p, CellWidth: 8, CellHeight: 16})())
	}

	// No protocol: the search screen says so, and so does a page.
	answer(tea.ImageProtocolHalfBlocks)
	none, ok := app.search.renderer.(imgrender.None)
	if !ok || app.search.systemMsg != none.Reason {
		t.Fatalf("renderer %#v, notice %q", app.search.renderer, app.search.systemMsg)
	}
	step(ViewChapterMsg{MangaID: "m", ChapterID: "c1", AllChapterIDs: []string{"c1"}})
	app.reader.loadPages(make([]string, 2))
	app.reader.step = stepRead
	app.reader.imageData[0] = tinyPNG(t)
	app.reader.failed[0] = errors.New("không vẽ được")
	if frame := app.reader.frameContent(); !strings.Contains(frame, none.Reason) {
		t.Errorf("the page does not say why it is missing:\n%q", frame)
	}

	// A late answer: the page is drawn after all, and the notice goes.
	step(uv.KittyGraphicsEvent{Payload: []byte("OK")})
	answer(tea.ImageProtocolHalfBlocks)
	if app.search.systemMsg != "" {
		t.Errorf("notice still shown: %q", app.search.systemMsg)
	}
	if app.reader.renderer != app.search.renderer || !app.reader.isLoading || app.reader.failed[0] != nil {
		t.Errorf("reader not drawn again: loading=%v failed=%v", app.reader.isLoading, app.reader.failed[0])
	}
	done, ok := app.reader.renderCmd(0)().(renderDoneMsg)
	if !ok || done.err != nil || !strings.HasPrefix(done.img.EscapeSequence, "\x1b_G") {
		t.Errorf("page rendered as %.20q, %v; want Kitty", done.img.EscapeSequence, done.err)
	}
}

func TestNoCoverIsFetchedWithoutImages(t *testing.T) {
	m, _ := splitSearchModelWithCover()
	m, cmd := m.update(rendererMsg{imgrender.None{Reason: "x"}})
	if cmd != nil || m.coverLoading || m.currentCover != nil {
		t.Errorf("a cover is loaded for a terminal that cannot show it")
	}
}

func TestOlderFrameIsNotWrittenOverANewerOne(t *testing.T) {
	m := newReadingModel(2)
	const sixel = "\x1bPq#0\x1b\\"
	m.setCached(0, imgrender.RenderedImage{EscapeSequence: sixel, WidthPx: 80, HeightPx: 160})
	first := m.paintCmd("FIRST")
	m.lastPage = image.Rect(0, 0, 80, 160) // the second one would be drawn over it
	second := m.paintCmd(clearScreenSeq + sixel)
	if got := collectRawPayloads(second); !strings.Contains(got, clearScreenSeq+sixel) {
		t.Errorf("newest frame = %q, want it whole: the one before is not on screen", got)
	}
	if got := collectRawPayloads(first); got != "" {
		t.Errorf("the older frame was still written: %q", got)
	}
}

func TestResizeOnSearchPaintsNoReaderFrame(t *testing.T) {
	_, cmd := NewAppModel("dev").Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if got := collectRawPayloads(cmd); strings.Contains(got, "danh sách ảnh") {
		t.Errorf("the closed reader painted over the search screen: %q", got)
	}
}
