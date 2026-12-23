package tui

import (
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/storage"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestReadingGoesOnWhenANewVolumeRenamesAChapter(t *testing.T) {
	const (
		v1c1 = `{"id":"v1c1","attributes":{"volume":"1","chapter":"1"}}`
		v1c2 = `{"id":"v1c2","attributes":{"volume":"1","chapter":"2"}}`
		v1c3 = `{"id":"v1c3","attributes":{"volume":"1","chapter":"3"}}`
		v2c1 = `{"id":"v2c1","attributes":{"volume":"2","chapter":"1"}}`
		v2c2 = `{"id":"v2c2","attributes":{"volume":"2","chapter":"2"}}`
	)
	var feed []string
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		body := `{"data":[` + strings.Join(feed, ",") + `]}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	provider := api.NewMangaDexProvider()
	open := func(resume string) (ChapterListModel, tea.Cmd) {
		m := NewChapterListModel("volumes", "T", provider)
		m.resumeChapterID = resume
		updated, cmd := m.Update(m.Init()())
		return updated.(ChapterListModel), cmd
	}
	t.Cleanup(func() { _ = storage.DeleteHistory("volumes", "MangaDex") })

	// Chapter 1 is read to the end and chapter 2 left on its fifth page.
	feed = []string{v1c1, v1c2, v1c3}
	m, _ := open("")
	if got := chapterLabel(m.chapters[0]); got != "1" {
		t.Fatalf("label before the new volume = %q, want 1", got)
	}
	saveHistoryCmd("volumes", "T", "MangaDex", "", "v1c1", chapterLabel(m.chapters[0]), 9, true)()
	saveHistoryCmd("volumes", "T", "MangaDex", "", "v1c2", chapterLabel(m.chapters[1]), 4, false)()

	// The API lists equal numbers in any order.
	feed = []string{v2c1, v1c1, v2c2, v1c2, v1c3}
	m, cmd := open("v1c2")
	if cmd == nil {
		t.Fatal("the saved chapter does not open from history")
	}
	msg := cmd().(ViewChapterMsg)
	if msg.ChapterID != "v1c2" || msg.ChapterNumber != "Vol. 1 Ch. 2" {
		t.Errorf("history opens %s %q, want v1c2", msg.ChapterID, msg.ChapterNumber)
	}
	if want := []string{"v1c1", "v1c2", "v1c3", "v2c1", "v2c2"}; !slices.Equal(msg.AllChapterIDs, want) {
		t.Errorf("reading order = %v, want %v", msg.AllChapterIDs, want)
	}
	if h, ok := storage.GetHistory("volumes", "MangaDex"); !ok || h.PageIndex != 4 {
		t.Errorf("saved position = %+v, want page index 4", h)
	}
	view := ansi.Strip(m.View().Content)
	for line, want := range map[string]bool{
		"✓ Vol. 1 Ch. 1": true, "✓ Vol. 2 Ch. 1": false, "✓ Vol. 1 Ch. 2": false, "✓ Ch. 3": false,
	} {
		if strings.Contains(view, line) != want {
			t.Errorf("%q in the list = %v, want %v\n%s", line, !want, want, view)
		}
	}
	if !strings.Contains(view, "Vol. 1 Ch. 2 - Không tiêu đề [Đang đọc]") {
		t.Errorf("the saved chapter is not marked as being read:\n%s", view)
	}

	// Next goes on inside the volume; the new label is what history keeps.
	reader := NewReaderModel("volumes", "T", msg.ChapterID, msg.ChapterNumber, msg.AllChapterIDs, msg.ChapterIndex, -1, provider)
	reader.allChapterNumbers = msg.AllChapterNumbers
	next := chapterNavCmd(msg.AllChapterIDs[msg.ChapterIndex+1], "volumes", "T", reader.allChapterIDs, reader.allChapterNumbers, msg.ChapterIndex+1, 0)().(ViewChapterMsg)
	if next.ChapterID != "v1c3" || next.ChapterNumber != "3" {
		t.Errorf("next chapter = %s %q, want v1c3", next.ChapterID, next.ChapterNumber)
	}
	saveHistoryCmd("volumes", "T", "MangaDex", "", "v2c1", msg.AllChapterNumbers[3], 0, true)()
	m, _ = open("")
	h, _ := storage.GetHistory("volumes", "MangaDex")
	if historyChapterLabel(*h) != "Vol. 2 Ch. 1" || !slices.Equal(h.ReadChapters, []string{"v1c1", "v2c1"}) || m.chapters[m.cursor].ID != "v2c1" {
		t.Errorf("after reading volume 2: %+v, cursor on %s", h, m.chapters[m.cursor].ID)
	}
}
