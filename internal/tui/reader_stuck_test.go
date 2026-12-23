package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func TestWebtoonScrollUpToFailedPageShowsItsError(t *testing.T) {
	m := webtoonModel()
	m.currentIdx, m.scaled = 1, nil
	m.markFailed(0, errors.New("unknown format")) // downloaded, but not an image

	m, _ = m.scrollPage(-1)
	if m.currentIdx != 0 || !strings.Contains(m.frameContent(), "[r] Thử lại") {
		t.Fatalf("page %d shows %q, want the error of page index 0", m.currentIdx, m.frameContent())
	}
	if m = press(m, "right"); m.currentIdx != 1 {
		t.Error("the reader is stuck on the failed page")
	}
}

func TestKeysAfterEscDoNothing(t *testing.T) {
	m, _ := newReadingModel(3).update(key("esc"))
	// A second esc would clear the screen again, over the chapter list.
	if _, cmd := m.update(key("esc")); cmd != nil {
		t.Error("a second esc still ran after the reader was left")
	}
	if _, cmd := m.update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); cmd == nil {
		t.Error("ctrl+c must quit at any time")
	}
}

func TestSavedImageNoticeIsCleared(t *testing.T) {
	// The timer started by ctrl+d may end before a slow original is saved.
	for _, msg := range []imageSavedMsg{{path: "/x.jpg"}, {err: errors.New("disk full")}} {
		if m, cmd := newReadingModel(1).update(msg); m.flashMsg == "" || cmd == nil {
			t.Errorf("%+v: flash %q stays on screen", msg, m.flashMsg)
		}
	}
}

// TestExportWhilePagesArrive fails under -race when the export shares the page
// list with Update.
func TestExportWhilePagesArrive(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := newReadingModel(1)
	m.provider = urlProvider{}
	m.imageData[0] = tinyPNG(t)
	m, cmd := m.update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	done := make(chan tea.Msg)
	go func() { done <- cmd() }()
	m.update(downloadProgressMsg{index: 0, chapterID: "c1", data: tinyPNG(t)})
	if msg := (<-done).(cbzExportedMsg); msg.err != nil {
		t.Fatal(msg.err)
	}
}

// renderedPages runs cmd and lists the pages it rendered.
func renderedPages(cmd tea.Cmd) []int {
	var pages []int
	for _, msg := range collectMessages(cmd) {
		if r, ok := msg.(renderDoneMsg); ok {
			pages = append(pages, r.index)
		}
	}
	slices.Sort(pages)
	return pages
}

func TestPagesAheadAreRenderedWhileReading(t *testing.T) {
	m := newReadingModel(10)
	for i := range 4 {
		m.imageData[i] = tinyPNG(t)
		m.setCached(i, imgrender.RenderedImage{WidthPx: 1, HeightPx: 1})
	}
	m.imageData[4] = tinyPNG(t)

	m, cmd := m.goToPage(1)
	if got := renderedPages(cmd); !slices.Equal(got, []int{4}) {
		t.Errorf("turning to page index 1 rendered %v, want 4", got)
	}
	m, _ = m.goToPage(2)
	_, cmd = m.update(downloadProgressMsg{index: 5, chapterID: "c1", data: tinyPNG(t)})
	if got := renderedPages(cmd); !slices.Equal(got, []int{5}) {
		t.Errorf("page index 5 arriving rendered %v, want 5", got)
	}
}

func TestPageAheadIsRenderedOnce(t *testing.T) {
	m := newReadingModel(3)
	m.imageData[1] = tinyPNG(t)
	first := renderedPages(m.continueLoading())
	// Each scroll of a long page ends here, before the slow render does.
	if again := renderedPages(m.continueLoading()); len(first) != 1 || len(again) != 0 {
		t.Errorf("rendered %v, then %v while that was running", first, again)
	}

	m, _ = m.update(renderDoneMsg{index: 1, chapterID: "c1", err: errors.New("unknown format")})
	if again := renderedPages(m.continueLoading()); len(again) != 0 {
		t.Errorf("page that cannot be decoded rendered again: %v", again)
	}
}

func TestWebtoonPageTurnsKeepTheScaledPage(t *testing.T) {
	m := newReadingModel(8)
	m.fitWidth, m.provider = true, urlProvider{}
	for i := range m.imageData {
		m.imageData[i] = tinyPNG(t)
	}
	// run delivers every render, and those they lead to.
	run := func(cmd tea.Cmd) {
		for queue := collectMessages(cmd); len(queue) > 0; queue = queue[1:] {
			if r, ok := queue[0].(renderDoneMsg); ok {
				m, cmd = m.update(r)
				queue = append(queue, collectMessages(cmd)...)
			}
		}
	}
	run(m.startReading())
	for page := range 5 {
		if m.currentIdx != page || m.scaledFor(page) == nil {
			t.Fatalf("page index %d (want %d) has to be decoded again to scroll", m.currentIdx, page)
		}
		var cmd tea.Cmd
		m, cmd = m.goToPage(page + 1)
		run(cmd)
	}
}

func TestSavingNoticeStaysUntilTheResult(t *testing.T) {
	m := newReadingModel(1)
	m.provider, m.imageData[0] = urlProvider{}, tinyPNG(t)
	t.Setenv("HOME", t.TempDir())
	_, cmd := m.update(tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl})
	for _, msg := range collectMessages(cmd) {
		if _, ok := msg.(clearFlashMsg); ok {
			t.Error("a timer started before the save clears its result early")
		}
	}
}

func TestWebtoonPageTurnBackShowsTheTop(t *testing.T) {
	m := webtoonModel()
	for i := range m.imageData {
		m.setCached(i, imgrender.RenderedImage{EscapeSequence: "TOP", WidthPx: 1, HeightPx: 1})
	}
	m.scrollRow = 50
	m.window = windowFrame{idx: 0, chapterID: m.chapterID, scroll: 50, img: imgrender.RenderedImage{EscapeSequence: "MIDDLE"}, ok: true}
	m = press(m, "right", "left")
	if img, ok := m.currentFrame(); !ok || m.scrollRow != 0 || img.EscapeSequence != "TOP" {
		t.Errorf("row %d shows %q, want the top of the page", m.scrollRow, img.EscapeSequence)
	}
}
