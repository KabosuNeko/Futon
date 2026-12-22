package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/models"
)

func TestExportResultShowsOnTheOpenScreen(t *testing.T) {
	read := ViewChapterMsg{MangaID: "A", ChapterID: "c1", AllChapterIDs: []string{"c1"}}
	results := map[string]tea.Msg{
		"ctrl+e": cbzExportedMsg{path: "/x.cbz"},
		"ctrl+a": batchExportMsg{mangaID: "A", done: 1, total: 1, final: true},
	}
	for key, result := range results {
		for _, leave := range []tea.Msg{read, BackToSearchMsg{}} {
			m, _ := sendApp(staleApp(t),
				ViewMangaMsg{MangaID: "A", Title: "A", ProviderName: "MangaDex"}, chaptersReadyMsg{},
				chaptersLoadedMsg{MangaID: "A", Chapters: []models.Chapter{{ID: "c1", Number: "1"}}})
			m.chapter.flashMsg = "Đang xuất..."
			m, _ = sendApp(m, leave, result)
			shown := m.search.flashMsg
			if m.state == stateReader {
				shown = m.reader.flashMsg
			}
			if shown == "" || m.chapter.flashMsg != "" {
				t.Errorf("%s then %T: open screen shows %q, chapter list keeps %q", key, leave, shown, m.chapter.flashMsg)
			}
		}
	}
}

func TestClearFlashReachesHiddenScreens(t *testing.T) {
	m := staleApp(t)
	m.search.flashMsg, m.chapter.flashMsg = "a", "b"
	m.state = stateReader
	m.reader = NewReaderModel("m1", "Title", "c1", "1", nil, 0, 0, nil)
	m, _ = sendApp(m, clearFlashMsg{})
	if m.search.flashMsg != "" || m.chapter.flashMsg != "" {
		t.Errorf("flash left on hidden screens: %q, %q", m.search.flashMsg, m.chapter.flashMsg)
	}
}
