package tui

import (
	"context"
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
)

func staleApp(t *testing.T) AppModel {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	return NewAppModel("dev")
}

func sendApp(m AppModel, msgs ...tea.Msg) (AppModel, tea.Cmd) {
	var cmd tea.Cmd
	for _, msg := range msgs {
		var next tea.Model
		next, cmd = m.Update(msg)
		m = next.(AppModel)
	}
	return m, cmd
}

func TestLateChapterListOfAnotherMangaIgnored(t *testing.T) {
	m, _ := sendApp(staleApp(t),
		ViewMangaMsg{MangaID: "B", Title: "B", ProviderName: "TruyenQQ"}, chaptersReadyMsg{},
		chaptersLoadedMsg{MangaID: "B", Chapters: []models.Chapter{{ID: "b1"}}},
		chaptersLoadedMsg{MangaID: "A", Chapters: []models.Chapter{{ID: "a1"}}})
	if len(m.chapter.chapters) != 1 || m.chapter.chapters[0].ID != "b1" {
		t.Errorf("chapters = %v, want those of B", m.chapter.chapters)
	}
}

func TestLatePagesOfAnotherChapterIgnored(t *testing.T) {
	m, _ := sendApp(staleApp(t),
		ViewChapterMsg{MangaID: "A", ChapterID: "c2", AllChapterIDs: []string{"c1", "c2"}, ChapterIndex: 1},
		pagesLoadedMsg{ChapterID: "c2", URLs: []string{"c2-p1"}},
		pagesLoadedMsg{ChapterID: "c1", URLs: []string{"c1-p1"}})
	if len(m.reader.urls) != 1 || m.reader.urls[0] != "c2-p1" {
		t.Errorf("urls = %v, want those of c2", m.reader.urls)
	}
}

func TestFeedKeepsLoadingBehindChapterList(t *testing.T) {
	rest := make(chan api.Snapshot, 1)
	rest <- api.Snapshot{Manga: []models.Manga{{ID: "1"}, {ID: "2"}}, Final: true}
	m, cmd := sendApp(staleApp(t),
		searchInitMsg{},
		ViewMangaMsg{MangaID: "A", ProviderName: "MangaDex"}, chaptersReadyMsg{},
		resultsMsg{Stream: &resultStream{snapshots: rest}})
	if cmd == nil {
		t.Fatal("the result stream was dropped")
	}
	m, _ = sendApp(m, cmd(), BackToSearchMsg{})
	if m.search.isSearching || len(m.search.results) != 2 {
		t.Errorf("isSearching = %v, results = %d; want a finished feed of 2", m.search.isSearching, len(m.search.results))
	}
}

func TestFeedResultsLeaveFavoritesTabAlone(t *testing.T) {
	m := testSearchModel()
	m.view = viewFavorites
	m.isSearching = true
	m.favorites = []storage.FavoriteManga{{MangaID: "one"}, {MangaID: "two"}, {MangaID: "three"}}
	m.cursor = 2
	for _, msg := range []resultsMsg{
		{Manga: []models.Manga{{ID: "1"}}, Stream: &resultStream{}},
		{Manga: []models.Manga{{ID: "1"}}},
		{Err: errors.New("boom")},
	} {
		next, _ := m.Update(msg)
		m = next.(SearchModel)
		if focused, _ := m.focusedManga(); focused.ID != "three" || m.err != nil {
			t.Fatalf("after %+v: focused %q, err %v; want three and no error", msg, focused.ID, m.err)
		}
	}
}

// Leaving a chapter cancels its requests, so their replies come at once.
func TestLateRepliesDoNotStopAChapterChange(t *testing.T) {
	canceled := errors.New("context canceled")
	loading, reading := NewReaderModel("m1", "T", "c1", "1", []string{"c1", "c2"}, 0, 0, nil), newReadingModel(2)
	onlyFirst := newReadingModel(2)
	onlyFirst.imageData[0] = []byte{1}
	for name, tc := range map[string]struct {
		m     ReaderModel
		reply tea.Msg
	}{
		"page list":          {loading, pagesLoadedMsg{ChapterID: "c1", URLs: []string{"u"}}},
		"page list canceled": {loading, pagesLoadedMsg{ChapterID: "c1", Err: canceled}},
		"page":               {reading, downloadProgressMsg{index: 0, chapterID: "c1", data: []byte{1}}},
		"page canceled":      {reading, downloadProgressMsg{index: 0, chapterID: "c1", err: canceled}},
		"other page":         {onlyFirst, downloadProgressMsg{index: 1, chapterID: "c1", data: []byte{1}}},
		"failed render":      {onlyFirst, renderDoneMsg{index: 0, chapterID: "c1", err: errors.New("unknown format")}},
	} {
		m, _ := press(tc.m, "j").update(tc.reply)
		if m.step != stepLoadingNext {
			t.Errorf("%s: step = %v, want the next chapter still opening", name, m.step)
		}
	}
}

func TestLatePageListErrorKeepsTheOpenPages(t *testing.T) {
	// The chapter was opened, left and opened again.
	m := newReadingModel(2)
	m, _ = m.update(pagesLoadedMsg{ChapterID: "c1", Err: errors.New("canceled")})
	if m.step != stepRead || m.total != 2 {
		t.Errorf("step = %v with %d pages, want the open page kept", m.step, m.total)
	}
}

// slowProvider answers a chapter list only once the request is cancelled.
type slowProvider struct{ pagedProvider }

func (slowProvider) FetchChapters(ctx context.Context, _ string) ([]models.Chapter, error) {
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-time.After(5 * time.Second):
		return nil, errors.New("not cancelled")
	}
}

func TestLeavingTheChapterListDropsItsRequest(t *testing.T) {
	m := NewChapterListModel("A", "T", slowProvider{})
	reply := make(chan tea.Msg, 1)
	fetch := m.Init()
	go func() { reply <- fetch() }()
	m.Update(key("esc"))
	// The reply would replace the list when the same manga is opened again.
	if msg := <-reply; msg != nil {
		t.Errorf("the chapter list that was left still answered: %+v", msg)
	}
}
