package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/models"
)

// pagedProvider returns one fixed page of manga per FetchLatest call.
type pagedProvider struct {
	name  string
	pages map[int][]models.Manga
}

func (p pagedProvider) Name() string { return p.name }

func (p pagedProvider) Search(context.Context, string) ([]models.Manga, error) {
	return nil, nil
}

func (p pagedProvider) FetchLatest(_ context.Context, page int) ([]models.Manga, error) {
	return p.pages[page], nil
}

func (p pagedProvider) Filter(_ context.Context, opts api.FilterOptions) ([]models.Manga, error) {
	return p.pages[opts.Page], nil
}

func (p pagedProvider) FetchChapters(context.Context, string) ([]models.Chapter, error) {
	return nil, nil
}

func (p pagedProvider) FetchPages(context.Context, string) ([]string, error) { return nil, nil }

// runResults drives a result request to its final snapshot.
func runResults(t *testing.T, m SearchModel, cmd tea.Cmd) SearchModel {
	t.Helper()
	for cmd != nil {
		var next tea.Cmd
		for _, msg := range collectMessages(cmd) {
			if res, ok := msg.(resultsMsg); ok {
				updated, c := m.Update(res)
				m = updated.(SearchModel)
				if res.Stream != nil { // after the last one only timers follow
					next = c
				}
			}
		}
		cmd = next
	}
	return m
}

func TestFeedLoadsNextPageAtEndOfList(t *testing.T) {
	p := pagedProvider{name: "P", pages: map[int][]models.Manga{
		1: {{ID: "a"}, {ID: "b"}},
		2: {{ID: "b"}, {ID: "c"}}, // "b" moved onto page 2 meanwhile
	}}
	m := NewSearchModel([]api.MangaProvider{p})
	m.providerToggles = []bool{true}

	m = runResults(t, m, m.requestResults(resultsLatest, 1, false))
	if len(m.results) != 2 || !m.hasMore {
		t.Fatalf("page 1: results=%d hasMore=%v", len(m.results), m.hasMore)
	}

	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = updated.(SearchModel)
	if !m.loadingMore {
		t.Fatal("reaching the last item did not request the next page")
	}
	m = runResults(t, m, cmd)

	var ids []string
	for _, r := range m.results {
		ids = append(ids, r.ID)
	}
	if strings.Join(ids, ",") != "a,b,c" {
		t.Errorf("results = %v, want a,b,c (appended, deduplicated)", ids)
	}
	if m.cursor != 1 {
		t.Errorf("cursor = %d, want 1 (appending must not jump to the top)", m.cursor)
	}
	if m.page != 2 {
		t.Errorf("page = %d, want 2", m.page)
	}

	// Page 3 is empty: the list is exhausted.
	m.cursor = len(m.results) - 1
	m = runResults(t, m, m.maybeLoadMore())
	if m.hasMore {
		t.Error("an empty page must end paging")
	}
	if m.maybeLoadMore() != nil {
		t.Error("no more pages should be requested after the end")
	}
}

func TestSearchResultsAreNotPaged(t *testing.T) {
	m := testSearchModel()
	m.listMode = resultsSearch
	m.hasMore = true
	m.results = []models.Manga{{ID: "a"}}
	if m.maybeLoadMore() != nil {
		t.Error("search results must not request more pages")
	}
}

func TestNewRequestCancelsInFlightOne(t *testing.T) {
	m := testSearchModel()
	_ = m.requestResults(resultsLatest, 1, false)
	first := m.cancelRequest
	ctxCanceled := false
	m.cancelRequest = func() { ctxCanceled = true; first() }

	_ = m.requestResults(resultsSearch, 1, false)
	if !ctxCanceled {
		t.Error("starting a new request did not cancel the previous one")
	}
}

// flakyProvider fails its first request for page 2.
type flakyProvider struct {
	pagedProvider
	failed *bool
}

func (p flakyProvider) FetchLatest(ctx context.Context, page int) ([]models.Manga, error) {
	if page == 2 && !*p.failed {
		*p.failed = true
		return nil, errors.New("offline")
	}
	return p.pagedProvider.FetchLatest(ctx, page)
}

func TestFailedNextPageIsRequestedAgain(t *testing.T) {
	p := flakyProvider{pagedProvider{name: "P", pages: map[int][]models.Manga{
		1: {{ID: "a"}},
		2: {{ID: "b"}},
	}}, new(bool)}
	m := NewSearchModel([]api.MangaProvider{p})
	m.providerToggles = []bool{true}
	m = runResults(t, m, m.requestResults(resultsLatest, 1, false))

	m = runResults(t, m, m.maybeLoadMore()) // page 2 fails
	if !m.hasMore || m.page != 1 {
		t.Fatalf("after a failed page: hasMore=%v page=%d, want true and 1", m.hasMore, m.page)
	}
	m = runResults(t, m, m.maybeLoadMore()) // and is asked for again
	if len(m.results) != 2 || m.results[1].ID != "b" {
		t.Errorf("results = %+v, want page 2 loaded on retry", m.results)
	}
}

func TestCursorFollowsItsMangaWhenResultsAreRanked(t *testing.T) {
	a, b, c := models.Manga{ID: "a", Provider: "P"}, models.Manga{ID: "b", Provider: "P"}, models.Manga{ID: "c", Provider: "Q"}
	for _, tc := range []struct{ cursor, want int }{{0, 0}, {1, 2}} {
		m := testSearchModel()
		m.listMode, m.results, m.cursor = resultsSearch, []models.Manga{a, b}, tc.cursor
		updated, _ := m.Update(resultsMsg{Manga: []models.Manga{c, a, b}, RequestID: m.pendingSeq})
		if got := updated.(SearchModel).cursor; got != tc.want {
			t.Errorf("cursor %d moved to %d, want %d", tc.cursor, got, tc.want)
		}
	}
}

func TestDownOnTheLastRowRetriesAFailedPage(t *testing.T) {
	m := testSearchModel()
	m.listMode, m.page, m.hasMore = resultsLatest, 1, true
	m.results = []models.Manga{{ID: "a", Provider: "P"}}
	down := func() {
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = updated.(SearchModel)
	}
	for try := 1; try <= 2; try++ {
		before := m.pendingSeq
		down()
		down() // while the page loads: must not ask twice
		if !m.loadingMore || m.page != 2 || m.pendingSeq != before+1 {
			t.Fatalf("try %d: loadingMore=%v page=%d requests=%d, want page 2 requested once", try, m.loadingMore, m.page, m.pendingSeq-before)
		}
		updated, _ := m.Update(resultsMsg{Err: errors.New("offline"), RequestID: m.pendingSeq})
		m = updated.(SearchModel)
		if m.loadingMore || m.pendingSeq != before+1 {
			t.Fatal("the failed page is requested again without a key press")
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

func TestSearchRequestCmdStampsRequestID(t *testing.T) {
	cmd := searchRequestCmd(7, func() tea.Msg { return resultsMsg{} })
	msg, ok := cmd().(resultsMsg)
	if !ok {
		t.Fatalf("unexpected message type")
	}
	if msg.RequestID != 7 {
		t.Errorf("RequestID = %d, want 7", msg.RequestID)
	}
}

func TestStaleSearchSnapshotIgnored(t *testing.T) {
	m := testSearchModel()
	m.currentQuery = "new"
	m.isSearching = true
	m.pendingSeq = 2
	m.results = []models.Manga{{ID: "keep", Title: "Keep"}}

	updated, _ := m.Update(resultsMsg{
		Manga:     []models.Manga{{ID: "old", Title: "Old"}},
		RequestID: 1,
	})
	sm := updated.(SearchModel)
	if len(sm.results) != 1 || sm.results[0].ID != "keep" {
		t.Fatalf("stale snapshot replaced results: %+v", sm.results)
	}
	if !sm.isSearching {
		t.Error("stale final snapshot must not clear isSearching")
	}

	updated, _ = sm.Update(resultsMsg{RequestID: 1})
	if !updated.(SearchModel).isSearching {
		t.Error("stale final snapshot cleared isSearching")
	}

	updated, _ = sm.Update(resultsMsg{
		Manga:     []models.Manga{{ID: "new", Title: "New"}},
		RequestID: 2,
	})
	fresh := updated.(SearchModel)
	if len(fresh.results) != 1 || fresh.results[0].ID != "new" {
		t.Fatalf("current snapshot not applied: %+v", fresh.results)
	}
	if fresh.isSearching {
		t.Error("current final snapshot must clear isSearching")
	}
}

func TestReplyOfASourceTurnedOffKeepsTheNoSourceError(t *testing.T) {
	m := testSearchModel()
	next, _ := m.Update(searchInitMsg{}) // the first feed is on its way
	m, _ = next.(SearchModel).switchView(viewSources)
	m.providerToggles = []bool{false, false}
	m, _ = m.switchView(viewFeed)
	next, _ = m.Update(resultsMsg{Manga: []models.Manga{{ID: "1"}}})
	if m = next.(SearchModel); m.err != errNoSource || len(m.results) > 0 {
		t.Errorf("err = %v with %d results, want errNoSource", m.err, len(m.results))
	}
}

func TestFeedLoadsAgainAfterEverySourceWasOff(t *testing.T) {
	m := testSearchModel()
	m.results, m.page, m.hasMore = []models.Manga{{ID: "1"}}, 1, true
	_ = m.requestResults(resultsLatest, 2, true)
	m.providerToggles = []bool{false, false}
	m, _ = m.switchView(viewFeed)
	if _, ok := m.focusedManga(); ok {
		t.Error("enter still opens a result hidden by the error")
	}

	m.providerToggles[0] = true
	m, _ = m.switchView(viewFilters)
	if m, _, _ = m.handleKeyMsg(key("esc")); m.loadingMore || !m.isSearching {
		t.Errorf("loadingMore = %v, isSearching = %v; want the first page loading", m.loadingMore, m.isSearching)
	}
}
