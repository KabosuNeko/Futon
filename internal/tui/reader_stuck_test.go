package tui

import (
	"errors"
	"strings"
	"testing"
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
