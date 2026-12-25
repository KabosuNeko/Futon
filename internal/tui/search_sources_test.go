package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/storage"
)

func TestSourceToggleSavesInCommand(t *testing.T) {
	m := testSearchModel()
	m.view = viewSources
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	if updated.(SearchModel).providerToggles[0] {
		t.Fatal("space did not toggle the source")
	}
	if cmd == nil {
		t.Fatal("toggle must return a command that persists the change (no disk I/O in Update)")
	}
}

func TestSavedSourcesAllRemovedEnablesEverything(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := storage.SaveSources([]string{"OTruyen"}); err != nil {
		t.Fatal(err)
	}
	toggles := loadSourceToggles([]api.MangaProvider{api.NewMangaDexProvider(), api.NewBaoTangTruyenProvider()})
	for i, on := range toggles {
		if !on {
			t.Errorf("source %d disabled; a saved list of only removed sources must enable all", i)
		}
	}
}

func TestSourcesTabUsableWhileFeedHasError(t *testing.T) {
	m := testSearchModel()
	m.width, m.height = 120, 30
	m.err = errors.New("MangaDex: không kết nối được api.mangadex.org: connection refused")

	m, _ = m.switchView(viewSources)
	m.err = errors.New("feed failed again") // a late feed snapshot
	view := m.View().Content
	if strings.Contains(view, "Lỗi:") {
		t.Errorf("feed error hides the sources tab:\n%s", view)
	}
	if !strings.Contains(view, "MangaDex") || !strings.Contains(view, "BaoTangTruyen") {
		t.Errorf("sources list not shown:\n%s", view)
	}
}

func TestLegacySavedSourcesLongerThanProvidersAreKept(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// An old list: every source but MangaDex, including ones since removed.
	if err := storage.SaveSources([]string{"OTruyen", "TruyenGG", "FoxTruyen", "TruyenQQ", "BaoTangTruyen"}); err != nil {
		t.Fatal(err)
	}
	providers := []api.MangaProvider{api.NewMangaDexProvider(), api.NewTruyenQQProvider(), api.NewBaoTangTruyenProvider()}
	if got := loadSourceToggles(providers); got[0] || !got[1] || !got[2] {
		t.Errorf("toggles = %v, want MangaDex off as saved", got)
	}
}

func TestSourceCommandToggles(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	providers := []api.MangaProvider{api.NewBaoTangTruyenProvider(), api.NewMangaDexProvider()}
	m := NewSearchModel(providers)

	for i := range m.providers {
		if !m.providerToggles[i] {
			t.Fatalf("expected provider %d to be toggled on by default", i)
		}
	}

	for _, r := range "/src" {
		newM, _ := m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		m = newM.(SearchModel)
	}
	newM, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = newM.(SearchModel)
	if m.view != viewSources {
		t.Fatalf("expected showingSources after /src")
	}

	newM, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m = newM.(SearchModel)
	if m.providerToggles[0] {
		t.Errorf("expected provider 0 to be toggled off after space")
	}

	newM, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m = newM.(SearchModel)
	if !m.providerToggles[0] {
		t.Errorf("expected provider 0 to be toggled on after second space")
	}

	newM, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = newM.(SearchModel)
	if m.sourceCursor != 1 {
		t.Errorf("expected sourceCursor 1, got %d", m.sourceCursor)
	}

	newM, _ = m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	m = newM.(SearchModel)
	if m.providerToggles[1] {
		t.Errorf("expected provider 1 to be toggled off")
	}

	newM, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	m = newM.(SearchModel)
	if m.view == viewSources {
		t.Errorf("expected showingSources false after ESC")
	}

	m.providerToggles = []bool{true, false}
	m.view = viewFeed
	active := m.activeProviders()
	if len(active) != 1 {
		t.Fatalf("expected 1 active provider, got %d", len(active))
	}
	if active[0].Name() != "BaoTangTruyen" {
		t.Errorf("expected BaoTangTruyen, got %s", active[0].Name())
	}
}

func TestEnterInSourcesTabDoesNothing(t *testing.T) {
	for _, filter := range []string{"", "a"} { // "a" matches both sources
		t.Run("filter="+filter, func(t *testing.T) {
			m := testSearchModel()
			m, _ = m.switchView(viewSources)
			for _, r := range filter {
				next, _ := m.Update(key(string(r)))
				m = next.(SearchModel)
			}
			next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
			m = next.(SearchModel)
			m.providerToggles[0] = false
			seq := m.pendingSeq

			next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			m = next.(SearchModel)
			if m.view != viewSources {
				t.Errorf("view = %v, want the sources tab", m.view)
			}
			if m.input.Value() != filter || m.filterQuery != filter {
				t.Errorf("input = %q, filter = %q, want both %q", m.input.Value(), m.filterQuery, filter)
			}
			if m.sourceCursor != 1 {
				t.Errorf("sourceCursor = %d, want 1", m.sourceCursor)
			}
			if !slices.Equal(m.providerToggles, []bool{false, true}) {
				t.Errorf("toggles = %v, want [false true]", m.providerToggles)
			}
			if cmd != nil || m.pendingSeq != seq || m.isSearching {
				t.Error("enter started a request")
			}
		})
	}
}

func TestSlashCommandRunsInSourcesTab(t *testing.T) {
	m := testSearchModel()
	m, _ = m.switchView(viewSources)
	for _, r := range "/fav" {
		next, _ := m.Update(key(string(r)))
		m = next.(SearchModel)
	}
	next, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := next.(SearchModel).view; got != viewFavorites || cmd == nil {
		t.Errorf("view = %v, cmd nil = %v; want the favorites tab loading", got, cmd == nil)
	}
}

func TestInitWithNoEnabledSourceShowsError(t *testing.T) {
	m := testSearchModel()
	m.providerToggles = []bool{false, false}

	var init searchInitMsg
	for _, msg := range collectMessages(m.Init()) {
		if got, ok := msg.(searchInitMsg); ok {
			init = got
		}
	}
	if init.err != errNoSource {
		t.Fatalf("searchInitMsg.err = %v, want errNoSource", init.err)
	}

	updated, _ := m.Update(init)
	sm := updated.(SearchModel)
	if sm.err != errNoSource {
		t.Errorf("err = %v, want errNoSource", sm.err)
	}
	if sm.isSearching {
		t.Error("no-source init must not show a loading state")
	}
}
