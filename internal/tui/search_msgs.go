package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func (m SearchModel) handleFavoritesLoaded(msg favoritesLoadedMsg) (SearchModel, tea.Cmd) {
	m.loadingFavorites = false
	if msg.err != nil {
		m.err = msg.err
		return m, nil
	}
	m.favorites = msg.favorites
	m.cursor = 0
	m.viewportStart = 0
	return m, m.updateFocusedCover()
}

func (m SearchModel) handleHistoryLoaded(msg historyLoadedMsg) (SearchModel, tea.Cmd) {
	m.loadingHistory = false
	if msg.err != nil {
		m.err = msg.err
		return m, nil
	}
	m.history = msg.history
	m.cursor = 0
	m.viewportStart = 0
	return m, m.updateFocusedCover()
}

func (m SearchModel) handleSearchInit(msg searchInitMsg) (SearchModel, tea.Cmd) {
	if msg.err != nil {
		m.err = msg.err
		m.isSearching = false
		return m, nil
	}
	m.isSearching = true
	m.searchingProviders = m.activeProviderNames()
	return m, nil
}

func (m SearchModel) handleSearchTrigger(msg searchTriggerMsg) (SearchModel, tea.Cmd) {
	// A request in flight means enter already started this search.
	if msg.query == m.currentQuery && len(strings.TrimSpace(msg.query)) >= 3 && m.cancelRequest == nil {
		return m, m.requestResults(resultsSearch, 1, false)
	}
	return m, nil
}

func (m SearchModel) handleResults(msg resultsMsg) (SearchModel, tea.Cmd) {
	if msg.RequestID != m.pendingSeq {
		return m, nil
	}
	m.providerCounts = msg.ProviderCounts
	m.providerErrors = msg.ProviderErrors
	appending := m.loadingMore
	// Results can finish while another tab shows its own cursor and error.
	onFeed := m.view == viewFeed || m.view == viewFilters

	if msg.Stream != nil {
		next := searchRequestCmd(msg.RequestID, msg.Stream.Next())
		if len(msg.Manga) == 0 {
			return m, next
		}
		// Snapshots only grow, and the request already reset the cursor.
		m.results = m.mergeResults(msg.Manga)
		if onFeed {
			m.err = nil
		}
		return m, tea.Batch(next, m.updateFocusedCover())
	}

	m.isSearching = false
	m.loadingMore = false
	m.searchingProviders = nil
	m.cancelRequest = nil
	// Paged lists end when a page brings nothing new.
	merged := m.mergeResults(msg.Manga)
	m.hasMore = m.listMode != resultsSearch && len(merged) > len(m.appendBase)
	if appending {
		m.results = merged
		m.appendBase = nil
		if msg.Err != nil {
			// Every source failed: ask for this page again on the next try.
			m.page--
			m.hasMore = true
			m.flashMsg = fmt.Sprintf("Lỗi tải thêm: %v", msg.Err)
			return m, clearFlashAfter(3 * time.Second)
		}
		return m, nil
	}
	if len(msg.Manga) == 0 && msg.Err != nil {
		m.results = nil
		if !onFeed {
			return m, nil
		}
		m.err = msg.Err
		m.setCover(nil)
		m.currentCoverID = ""
		m.coverLoading = false
		return m, nil
	}
	// The final search results are re-ordered: follow the manga the cursor
	// was moved to. An untouched cursor stays on the best match.
	if onFeed && m.cursor > 0 && m.cursor < len(m.results) {
		at := m.results[m.cursor]
		m.cursor = max(0, slices.IndexFunc(msg.Manga, func(r models.Manga) bool { return r.Provider == at.Provider && r.ID == at.ID }))
	}
	m.results = msg.Manga
	if onFeed {
		m.err = nil
		m.adjustViewport()
	}
	return m, m.updateFocusedCover()
}

func (m SearchModel) handleCoverDebounce(msg coverDebounceMsg) (SearchModel, tea.Cmd) {
	focused, ok := m.focusedManga()
	if ok && focused.ID == msg.mangaID && focused.CoverURL == msg.coverURL {
		if msg.coverURL == "" {
			return m, m.lookupCover(focused)
		}
		return m, fetchAndRenderCoverCmd(m.providerByName(focused.Provider), msg.mangaID, msg.coverURL, m.previewBox())
	}
	return m, nil
}

func (m SearchModel) handleCoverRendered(msg coverRenderedMsg) (SearchModel, tea.Cmd) {
	if msg.err == nil {
		if len(m.coverCache) >= 50 {
			m.coverCache = make(map[coverCacheKey]imgrender.RenderedImage)
		}
		m.coverCache[coverCacheKey{msg.coverURL, msg.box}] = msg.rendered
		focused, ok := m.focusedManga()
		if ok && focused.ID == msg.mangaID && focused.CoverURL == msg.coverURL && msg.box == m.previewBox() {
			m.currentCoverBox = msg.box
			m.setCover(&msg.rendered)
			m.coverLoading = false
		}
	} else {
		focused, ok := m.focusedManga()
		if ok && focused.ID == msg.mangaID && focused.CoverURL == msg.coverURL {
			m.setCover(nil)
			m.coverLoading = false
			// A saved cover URL can go stale (re-uploaded covers): ask again.
			if m.canLookupCover(focused) {
				return m, m.lookupCover(focused)
			}
		}
	}
	return m, nil
}

func (m SearchModel) handleWindowSize(msg tea.WindowSizeMsg) (SearchModel, tea.Cmd) {
	m.width = msg.Width
	m.height = msg.Height
	m.adjustViewport()
	coverCmd := m.updateFocusedCover()
	return m, coverCmd
}

// handleInput passes msg to the text input and reacts to a changed text: it
// filters the list of a saved tab, or searches.
func (m SearchModel) handleInput(msg tea.Msg) (SearchModel, tea.Cmd) {
	var cmd tea.Cmd
	oldVal := m.input.Value()
	m.input, cmd = m.input.Update(msg)
	newVal := m.input.Value()

	if oldVal != newVal {
		trimmed := strings.TrimSpace(newVal)
		m.systemMsg = ""

		if m.view == viewFavorites || m.view == viewHistory || m.view == viewSources {
			m.filterQuery = trimmed
			m.cursor = 0
			m.viewportStart = 0
			m.sourceCursor = 0
			return m, tea.Batch(cmd, m.updateFocusedCover())
		}

		if trimmed == strings.TrimSpace(oldVal) && len(m.results) > 0 {
			return m, cmd // only spaces changed
		}

		m.cancelInFlight()

		if strings.HasPrefix(trimmed, "/") {
			m.currentQuery = ""
			m.resetSearchResults()
			return m, cmd
		}

		m.currentQuery = trimmed
		// Old results must not stay under enter while the new query waits.
		m.resetSearchResults()
		if len(trimmed) >= 3 {
			m.listMode = resultsSearch
			m.isSearching = true
			m.searchingProviders = m.activeProviderNames()
			return m, tea.Batch(cmd, debounceSearch(trimmed, 300*time.Millisecond))
		}
		if trimmed == "" {
			return m, tea.Batch(cmd, m.reloadEmptyFeed())
		}
	}

	return m, cmd
}
