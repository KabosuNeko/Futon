package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/models"
)

func TestSearchMouseWheelAndClick(t *testing.T) {
	provider := api.NewBaoTangTruyenProvider()
	m := NewSearchModel([]api.MangaProvider{provider})
	m.listMode = resultsSearch
	m.results = []models.Manga{
		{ID: "1", Title: "Manga 1"},
		{ID: "2", Title: "Manga 2"},
		{ID: "3", Title: "Manga 3"},
	}
	m.cursor = 0

	newM, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	sm := newM.(SearchModel)
	if sm.cursor != 1 {
		t.Errorf("expected cursor 1 after wheel down, got %d", sm.cursor)
	}

	newM2, _ := sm.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	sm2 := newM2.(SearchModel)
	if sm2.cursor != 0 {
		t.Errorf("expected cursor 0 after wheel up, got %d", sm2.cursor)
	}

	// Mouse click item index 2 (two rows below the first list item)
	newM3, _ := sm2.Update(tea.MouseClickMsg{Button: tea.MouseLeft, Y: sm2.listTopRow() + 2})
	sm3 := newM3.(SearchModel)
	if sm3.cursor != 2 {
		t.Errorf("expected cursor 2 after click item 2, got %d", sm3.cursor)
	}
}

func TestSearchTabCycleAndFilterModal(t *testing.T) {
	provider := api.NewBaoTangTruyenProvider()
	m := NewSearchModel([]api.MangaProvider{provider})
	m.view = viewFeed

	newM, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	sm := newM.(SearchModel)
	if sm.view != viewFavorites {
		t.Errorf("expected showingFavorites after tab 1")
	}

	newM, _ = sm.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	sm = newM.(SearchModel)
	if sm.view != viewHistory {
		t.Errorf("expected showingHistory after tab 2")
	}

	newM, _ = sm.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	sm = newM.(SearchModel)
	if sm.view != viewSources {
		t.Errorf("expected showingSources after tab 3")
	}

	newM, _ = sm.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	sm = newM.(SearchModel)
	if sm.view != viewFilters {
		t.Errorf("expected showingFilters after tab 4")
	}

	newM, _ = sm.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	sm = newM.(SearchModel)
	if sm.filterStatus != api.StatusOngoing {
		t.Errorf("expected filterStatus=1 (Ongoing), got %d", sm.filterStatus)
	}

	view := sm.View().Content
	if !strings.Contains(view, "BỘ LỌC TÌM KIẾM") {
		t.Errorf("expected filter modal in view, got:\n%s", view)
	}
}

func TestReaderMouseClicks(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", []string{"c1"}, 0, 0, nil)
	m.loadPages(make([]string, 3))
	m.step = stepRead
	m.width = 80

	newM, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 60})
	rm := newM.(ReaderModel)
	if rm.currentIdx != 1 {
		t.Errorf("expected currentIdx 1 after right click, got %d", rm.currentIdx)
	}

	rm.isLoading = false

	newM2, _ := rm.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 20})
	rm2 := newM2.(ReaderModel)
	if rm2.currentIdx != 0 {
		t.Errorf("expected currentIdx 0 after left click, got %d", rm2.currentIdx)
	}

	rm2.isLoading = false

	newM3, _ := rm2.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	rm3 := newM3.(ReaderModel)
	if rm3.currentIdx != 1 {
		t.Errorf("expected currentIdx 1 after wheel down, got %d", rm3.currentIdx)
	}
}

func TestChapterListMouseAndExportKey(t *testing.T) {
	provider := api.NewBaoTangTruyenProvider()
	m := NewChapterListModel("m1", "Title", provider)
	m.loading = false
	m.chapters = []models.Chapter{
		{ID: "c1", Number: "1", Title: "Chap 1"},
		{ID: "c2", Number: "2", Title: "Chap 2"},
		{ID: "c3", Number: "3", Title: "Chap 3"},
	}
	m.cursor = 0

	newM, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	cm := newM.(ChapterListModel)
	if cm.cursor != 1 {
		t.Errorf("expected cursor 1 after wheel down, got %d", cm.cursor)
	}

	newM2, _ := cm.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	cm2 := newM2.(ChapterListModel)
	if cm2.cursor != 0 {
		t.Errorf("expected cursor 0 after wheel up, got %d", cm2.cursor)
	}
}

func TestSearchShiftTabCyclesBackward(t *testing.T) {
	m := NewSearchModel([]api.MangaProvider{api.NewBaoTangTruyenProvider()})
	m.view = viewFeed

	checks := []struct {
		name  string
		check func(SearchModel) bool
	}{
		{"filters", func(s SearchModel) bool { return (s.view == viewFilters) }},
		{"sources", func(s SearchModel) bool { return (s.view == viewSources) }},
		{"history", func(s SearchModel) bool { return (s.view == viewHistory) && s.loadingHistory }},
		{"favorites", func(s SearchModel) bool { return (s.view == viewFavorites) && s.loadingFavorites }},
		{"feed", func(s SearchModel) bool { return (s.view == viewFeed) }},
	}

	for _, tc := range checks {
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
		m = updated.(SearchModel)
		if !tc.check(m) {
			t.Fatalf("shift+tab did not open %s", tc.name)
		}
	}
}

func TestChapterClickUsesLayout(t *testing.T) {
	m := NewChapterListModel("m1", "Title", nil)
	m.setSize(100, 30)
	m.loading = false
	m.chapters = []models.Chapter{{ID: "c1", Number: "1"}, {ID: "c2", Number: "2"}, {ID: "c3", Number: "3"}}

	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, Y: m.listTopRow() + 2})
	if got := updated.(ChapterListModel).cursor; got != 2 {
		t.Errorf("click on third chapter selected %d, want 2", got)
	}
}
