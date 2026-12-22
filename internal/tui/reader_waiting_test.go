package tui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func key(s string) tea.KeyPressMsg {
	switch s {
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

func press(m ReaderModel, keys ...string) ReaderModel {
	for _, k := range keys {
		m, _ = m.update(key(k))
	}
	return m
}

func TestPageStillDownloadingCanBeLeft(t *testing.T) {
	m := newReadingModel(5)
	m.loadPages(make([]string, 5))
	m.step, m.isLoading = stepDownload, false // the first page has not arrived
	m = press(m, "right", "right")
	if m.currentIdx != 2 || m.step != stepRead {
		t.Fatalf("page %d, step %v; want page index 2 in stepRead", m.currentIdx, m.step)
	}
	if m = press(m, "left"); m.currentIdx != 1 {
		t.Errorf("page %d after left, want 1", m.currentIdx)
	}

	// The page left behind arrives later: stored, without moving the reader.
	m, _ = m.update(downloadProgressMsg{index: 0, chapterID: "c1", data: []byte{1}})
	if m.currentIdx != 1 || !m.isLoading || len(m.imageData[0]) == 0 {
		t.Errorf("page %d loading=%v after a background download", m.currentIdx, m.isLoading)
	}
}

func TestScrollingWaitsForTheDownload(t *testing.T) {
	m := newReadingModel(5)
	m.isLoading = true
	for _, webtoon := range []bool{false, true} {
		m.fitWidth = webtoon
		got, _ := m.update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
		if got = press(got, "down"); got.currentIdx != 0 {
			t.Errorf("webtoon=%v: scrolling ran to page %d", webtoon, got.currentIdx)
		}
	}
}

func TestGoToPageDownloadsItNext(t *testing.T) {
	m := newReadingModel(30)
	m.imageData[0] = []byte{1}
	m.setCached(0, imgrender.RenderedImage{EscapeSequence: "IMG", WidthPx: 1, HeightPx: 1})
	m.downloading[1] = struct{}{}
	m.failed[21] = errors.New("404")
	m = press(m, "2", "5", "backspace", "1")
	if !strings.Contains(m.frameContent(), "Đến trang: 21") {
		t.Errorf("the typed number is not shown:\n%q", m.frameContent())
	}
	m = press(m, "backspace", "0", "enter")
	if m.currentIdx != 19 || m.pageInput != "" {
		t.Fatalf("page index %d input %q, want 19", m.currentIdx, m.pageInput)
	}
	running := []int{}
	for i := range m.downloading {
		running = append(running, i)
	}
	slices.Sort(running)
	if !slices.Equal(running, []int{1, 19, 20, 22}) {
		t.Errorf("downloading %v, want 1 (already running), 19, 20 and 22 (21 failed)", running)
	}

	if m = press(m, "9", "9", "enter"); m.currentIdx != 19 || !strings.Contains(m.flashMsg, "1-30") {
		t.Errorf("page 99: index %d, flash %q", m.currentIdx, m.flashMsg)
	}
	if m = press(m, "7", "esc"); m.exited || m.pageInput != "" {
		t.Errorf("esc while typing: exited=%v input=%q", m.exited, m.pageInput)
	}
	if m = press(m, "7", "right"); m.currentIdx != 20 || m.pageInput != "" {
		t.Errorf("another key: index %d input %q, want 20 and none", m.currentIdx, m.pageInput)
	}
}

func TestFailedPageListCanBeRetriedOrSkipped(t *testing.T) {
	m := NewReaderModel("m1", "T", "c1", "1", []string{"c1", "c2"}, 0, 0, urlProvider{urls: []string{"u"}})
	m, _ = m.update(pagesLoadedMsg{ChapterID: "c1", Err: errors.New("HTTP 503")})
	if frame := m.frameContent(); !strings.Contains(frame, "HTTP 503") || !strings.Contains(frame, "[r] Thử lại") {
		t.Errorf("error screen has no way out:\n%q", frame)
	}
	retried, cmd := m.update(key("r"))
	if cmd == nil || retried.step != stepFetchURLs {
		t.Fatalf("r: step %v, cmd nil=%v", retried.step, cmd == nil)
	}
	if msg, ok := cmd().(pagesLoadedMsg); !ok || len(msg.URLs) != 1 {
		t.Errorf("r fetched %+v, want the page list", msg)
	}
	next, cmd := m.update(key("j"))
	if cmd == nil || next.step != stepLoadingNext {
		t.Errorf("j: step %v, want the next chapter", next.step)
	}
}

func TestLeavingAChapterCancelsItsDownloads(t *testing.T) {
	started, stopped := make(chan struct{}, 8), make(chan struct{}, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
		stopped <- struct{}{}
	}))
	defer srv.Close()
	for _, leave := range []string{"esc", "j", "preloaded"} {
		m := newReadingModel(1)
		cmd := downloadOne(m.ctx, urlProvider{}, "c1", []string{srv.URL}, 0)
		done := make(chan tea.Msg, 1)
		go func() { done <- cmd() }()
		<-started
		if leave == "preloaded" {
			m.preloadedChapID, m.preloadedURLs = "c2", []string{"u"}
			if m = press(m, "j"); m.ctx.Err() != nil {
				t.Error("the new chapter starts with a cancelled context")
			}
		} else {
			press(m, leave)
		}
		select {
		case <-stopped:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: the download of the left chapter kept running", leave)
		}
		if msg := (<-done).(downloadProgressMsg); !errors.Is(msg.err, context.Canceled) {
			t.Errorf("%s: err = %v", leave, msg.err)
		}
	}
}
