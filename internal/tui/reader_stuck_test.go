package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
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
