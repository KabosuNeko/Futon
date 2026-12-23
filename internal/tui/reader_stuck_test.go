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
