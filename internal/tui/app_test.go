package tui

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/storage"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func openChapter(m AppModel, id string) AppModel {
	m, _ = sendApp(m, ViewChapterMsg{MangaID: "m", ChapterID: id, AllChapterIDs: []string{"c1", "c2"}})
	return m
}

func TestReaderChoicesOutliveTheReader(t *testing.T) {
	m := staleApp(t)
	saved := func(ud *storage.UserData) { ud.ReaderFitWidth, ud.ReaderHideFooter = true, true }
	if err := storage.UpdateUserData(saved); err != nil {
		t.Fatal(err)
	}
	if m = openChapter(m, "c1"); m.reader.fitWidth || m.reader.hideFooter {
		t.Error("the choices changed without a key press")
	}
	m = openChapter(NewAppModel("dev"), "c1")
	if !m.reader.fitWidth || !m.reader.hideFooter {
		t.Fatalf("first reader: fitWidth=%v hideFooter=%v, want the saved choices", m.reader.fitWidth, m.reader.hideFooter)
	}

	// Both are turned off with their keys, then the reader is left for the lists.
	m.reader.loadPages(make([]string, 1))
	m.reader.imageData[0] = tinyPNG(t)
	m.reader.step = stepRead
	m, _ = sendApp(m,
		tea.KeyPressMsg{Code: 'w', Text: "w"}, tea.KeyPressMsg{Code: 'h', Mod: tea.ModCtrl},
		BackToChaptersMsg{}, BackToSearchMsg{},
		ViewMangaMsg{MangaID: "m", ProviderName: "MangaDex"}, chaptersReadyMsg{})
	if m = openChapter(m, "c2"); m.reader.fitWidth || m.reader.hideFooter {
		t.Errorf("reader opened from the list: fitWidth=%v hideFooter=%v, want both off", m.reader.fitWidth, m.reader.hideFooter)
	}
}

func TestOpenedScreensGetTheTerminal(t *testing.T) {
	m := staleApp(t)
	view := ViewMangaMsg{MangaID: "m", ProviderName: "MangaDex"}
	m, _ = sendApp(m, view, chaptersReadyMsg{})
	m = openChapter(m, "c1")
	if m.chapter.width != 80 || m.chapter.height != 24 || m.reader.width != 80 || m.reader.height != 24 {
		t.Errorf("before the first resize: list %dx%d, reader %dx%d, want 80x24", m.chapter.width, m.chapter.height, m.reader.width, m.reader.height)
	}

	renderer := imgrender.None{Reason: "of the search screen"}
	m, _ = sendApp(m, BackToSearchMsg{}, rendererMsg{renderer}, tea.WindowSizeMsg{Width: 120, Height: 40}, view, chaptersReadyMsg{})
	if m.chapter.width != 120 || m.chapter.height != 40 {
		t.Errorf("chapter list is %dx%d, want 120x40", m.chapter.width, m.chapter.height)
	}
	m = openChapter(m, "c1")
	if m.reader.width != 120 || m.reader.height != 40 || m.reader.renderer != renderer || m.reader.provider != m.chapter.provider {
		t.Errorf("reader is %dx%d with %#v from %v", m.reader.width, m.reader.height, m.reader.renderer, m.reader.provider)
	}
}

func TestCoverIsClearedBeforeTheChapterListShows(t *testing.T) {
	m := staleApp(t)
	_, cmd := sendApp(m, ViewMangaMsg{MangaID: "m", ProviderName: "MangaDex"})
	msgs := collectMessages(cmd)
	clear := slices.IndexFunc(msgs, func(msg tea.Msg) bool { _, ok := msg.(tea.RawMsg); return ok })
	ready := slices.Index(msgs, tea.Msg(chaptersReadyMsg{}))
	if clear < 0 || ready < clear {
		t.Errorf("clear at %d, switch at %d of %#v", clear, ready, msgs)
	}
}

func TestNoticeBehindAnotherScreenPaintsNothing(t *testing.T) {
	m := staleApp(t)
	search, rendered := splitSearchModelWithCover()
	search.currentCover, search.currentCoverID, search.currentCoverBox = &rendered, "m1", search.previewBox()
	m.search = search
	m.search.coverKey = m.search.coverPaintState()
	m.state = stateChapters
	key := m.search.coverKey
	m, cmd := m.showNotice("Đã là bản mới nhất.")
	if m.search.systemMsg != "Đã là bản mới nhất." || cmd != nil || m.search.coverKey != key {
		t.Errorf("notice %q, cmd %v: want it kept for later without a paint", m.search.systemMsg, cmd != nil)
	}
	m.search.flashMsg = "x"
	if m, cmd = sendApp(m, clearFlashMsg{}); m.search.flashMsg != "" || cmd != nil {
		t.Errorf("flash %q, cmd %v: want it cleared without a paint", m.search.flashMsg, cmd != nil)
	}
}
