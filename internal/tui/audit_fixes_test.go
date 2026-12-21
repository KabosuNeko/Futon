package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
)

func TestLeavingBeforePagesLoadKeepsSavedPage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const mangaID = "early-esc"
	if err := storage.SaveHistory(mangaID, "T", "", "", "c1", "1", 30); err != nil {
		t.Fatal(err)
	}
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEsc}, {Code: 'c', Mod: tea.ModCtrl}} {
		m := NewReaderModel(mangaID, "T", "c1", "1", []string{"c1"}, 0, -1, nil)
		_, cmd := m.Update(key)
		execCmd(cmd)
		if h, ok := storage.GetHistory(mangaID, ""); !ok || h.PageIndex != 30 {
			t.Errorf("%s before the page list loads: history = %+v, want page 30", key, h)
		}
	}
}

func TestLongMessagesKeepTheScreen(t *testing.T) {
	long := "Đã xuất CBZ: ~/Downloads/Futon/" + strings.Repeat("Tên truyện rất dài ", 12) + ".cbz"
	m := testSearchModel()
	m.results = []models.Manga{{ID: "1", Title: "Naruto"}}
	m.flashMsg = long
	c := NewChapterListModel("A", "Naruto", nil)
	c.flashMsg = long
	sys := testSearchModel()
	sys.results = m.results
	sys.systemMsg = long
	for name, view := range map[string]string{
		"search flash": m.View().Content, "chapter flash": c.View().Content, "system message": sys.View().Content,
	} {
		if !strings.Contains(view, "Naruto") {
			t.Errorf("%s: the message replaced the screen", name)
		}
	}
}

func TestEmptyFeedReloadsAfterFavorite(t *testing.T) {
	m, _ := sendApp(staleApp(t), ViewMangaMsg{MangaID: "A", ProviderName: "MangaDex"}, chaptersReadyMsg{}, BackToSearchMsg{})
	if !m.search.isSearching {
		t.Error("back on an empty feed, nothing is loading")
	}
	m, _ = sendApp(staleApp(t))
	m.search.results = []models.Manga{{ID: "1"}}
	m, _ = sendApp(m, ViewMangaMsg{MangaID: "A", ProviderName: "MangaDex"}, chaptersReadyMsg{}, BackToSearchMsg{})
	if m.search.isSearching || len(m.search.results) != 1 {
		t.Error("a feed with results must stay as it was")
	}
}

func TestEnterAfterEditingQueryDoesNotOpenOldResult(t *testing.T) {
	m := testSearchModel()
	m.input.SetValue("naruto")
	m.listMode, m.currentQuery = resultsSearch, "naruto"
	m.results = []models.Manga{{ID: "naruto"}}
	next, _ := m.Update(tea.KeyPressMsg{Text: "x", Code: 'x'})
	if view := next.View().Content; !strings.Contains(view, "Đang tìm") {
		t.Error("the screen must say that the new query is being searched")
	}
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := next.(SearchModel); got.listMode != resultsSearch || !got.isSearching || got.currentQuery != "narutox" {
		t.Errorf("enter did not search the new query: %q, searching %v", got.currentQuery, got.isSearching)
	}
}

func TestFailedSourcesAreListedInOrder(t *testing.T) {
	m := testSearchModel()
	m.results = []models.Manga{{ID: "1"}}
	m.providerErrors = map[string]string{"TruyenQQ": "x", "MangaDex": "x", "CuuTruyen": "x"}
	m.providerCounts = map[string]int{"TruyenQQ": 0, "MangaDex": 0, "CuuTruyen": 0, "BaoTangTruyen": 3}
	if got := m.headerNotice(); !strings.Contains(got, "CuuTruyen, MangaDex, TruyenQQ lỗi (1/4 nguồn)") {
		t.Errorf("notice = %q", got)
	}
}
