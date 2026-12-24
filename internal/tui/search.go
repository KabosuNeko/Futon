package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

var filterStatusOptions = []string{"Tất cả", "Đang tiến hành", "Đã hoàn thành"}
var filterSortOptions = []string{"Mới cập nhật", "Độ phổ biến", "Đánh giá cao", "Tên (A-Z)"}
var filterGenreOptions = api.FilterGenres

// Rows of the filter modal, top to bottom.
const (
	filterRowStatus = iota
	filterRowSort
	filterRowGenre
	filterRowApply
	filterRowReset
	filterRowCount
)

// searchView is the tab shown on the search screen.
type searchView int

const (
	viewFeed searchView = iota
	viewFavorites
	viewHistory
	viewSources
	viewFilters
	viewCount
)

const searchPlaceholder = "Nhập tên manga cần tìm..."

type SearchModel struct {
	input            textinput.Model
	width            int
	height           int
	results          []models.Manga
	favorites        []storage.FavoriteManga
	history          []storage.ReadHistory
	view             searchView
	listMode         resultMode
	filterStatus     int
	filterSort       int
	filterGenre      int
	filterCursor     int
	cursor           int
	viewportStart    int
	isSearching      bool
	loadingFavorites bool
	loadingHistory   bool
	err              error
	currentQuery     string
	flashMsg         string

	searchingProviders []string
	providerCounts     map[string]int
	providerErrors     map[string]string

	filterQuery string
	systemMsg   string

	// pendingSeq identifies the newest result request; snapshots from older
	// requests are ignored (stale-response guard).
	pendingSeq int
	// cancelRequest aborts the in-flight result request when it is replaced.
	cancelRequest context.CancelFunc

	// Paging for the latest/filter lists: page is the last page requested,
	// appendBase holds the earlier pages while the next one streams in.
	page        int
	hasMore     bool
	loadingMore bool
	appendBase  []models.Manga

	providers       []api.MangaProvider
	providerToggles []bool
	sourceCursor    int
	sourceSaveSeq   int

	renderer   imgrender.Renderer
	coverCache map[coverCacheKey]imgrender.RenderedImage
	// coverLookups holds the fav/his entries whose missing cover was looked
	// up this session, so a source without one is asked only once.
	coverLookups   map[string]bool
	currentCover   *imgrender.RenderedImage
	currentCoverID string
	// currentCoverBox is the box currentCover was rendered for.
	currentCoverBox coverBox
	coverLoading    bool
	coverGen        int
	coverKey        coverPaintKey
}

func NewSearchModel(providers []api.MangaProvider) SearchModel {
	ti := textinput.New()
	ti.Placeholder = searchPlaceholder
	ti.Focus()
	ti.CharLimit = 156
	ti.SetWidth(40)

	toggles := loadSourceToggles(providers)

	return SearchModel{
		input:           ti,
		width:           80,
		height:          24,
		providers:       providers,
		providerToggles: toggles,
		page:            1,
		renderer:        imgrender.New(),
		coverCache:      make(map[coverCacheKey]imgrender.RenderedImage),
	}
}

// filteredIndices returns the indices of n items whose key contains the
// current filter query, or all indices when the query is empty.
func (m SearchModel) filteredIndices(n int, key func(int) string) []int {
	if m.filterQuery == "" {
		indices := make([]int, n)
		for i := range indices {
			indices[i] = i
		}
		return indices
	}
	var indices []int
	q := strings.ToLower(m.filterQuery)
	for i := 0; i < n; i++ {
		if strings.Contains(strings.ToLower(key(i)), q) {
			indices = append(indices, i)
		}
	}
	return indices
}

func (m SearchModel) filteredFavIndices() []int {
	return m.filteredIndices(len(m.favorites), func(i int) string { return m.favorites[i].Title })
}

func (m SearchModel) filteredHistoryIndices() []int {
	return m.filteredIndices(len(m.history), func(i int) string {
		if m.history[i].MangaTitle != "" {
			return m.history[i].MangaTitle
		}
		return m.history[i].MangaID
	})
}

func (m SearchModel) filteredProviderIndices() []int {
	return m.filteredIndices(len(m.providers), func(i int) string { return m.providers[i].Name() })
}

func (m SearchModel) Init() tea.Cmd {
	active := m.activeProviders()
	if len(active) == 0 {
		return tea.Batch(
			textinput.Blink,
			func() tea.Msg { return searchInitMsg{err: errNoSource} },
		)
	}
	return tea.Batch(
		textinput.Blink,
		func() tea.Msg { return searchInitMsg{} },
		searchRequestCmd(0, latestAllCmd(context.Background(), active, 1)),
	)
}

// searchInitMsg marks the initial feed load as in progress once the model is
// running; the constructor stays quiet so tests can build a SearchModel without
// a pending search.
type searchInitMsg struct {
	err error
}

// noticeMsg shows a line above the lists; it takes a row from them.
type noticeMsg string

// Update wraps message handling with the out-of-band cover paint: whenever the
// cover image or the pane geometry changes, a deferred tea.Raw command clears
// and redraws the preview cover.
func (m SearchModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	newM, cmd := m.update(msg)
	// A resize or a notice line can change the card under the cover.
	if newM.currentCoverID != "" && newM.previewBox() != newM.currentCoverBox {
		cmd = tea.Batch(cmd, newM.updateFocusedCover())
	}
	if key := newM.coverPaintState(); key != m.coverKey {
		// Sixel images are plain pixels in cells that the renderer thinks are
		// blank, so they stay until erased when the preview area moves or goes.
		// The renderer must do it: it may draw the new view before a tea.Raw
		// erase is written, which then wipes cells it will not draw again.
		if old := m.coverKey; old.isSplit && !sameCoverArea(old, key) {
			cmd = tea.Batch(tea.ClearScreen, cmd)
		}
		newM.coverKey = key
		cmd = tea.Batch(cmd, tea.Tick(coverPaintDelay, func(time.Time) tea.Msg {
			return coverPaintMsg{key: key}
		}))
	}
	return newM, cmd
}

func (m SearchModel) update(msg tea.Msg) (SearchModel, tea.Cmd) {
	var cmd tea.Cmd

	switch msg := msg.(type) {
	case tea.MouseMsg:
		if newM, cmd, handled := m.handleMouseMsg(msg); handled {
			return newM, cmd
		}

	case tea.KeyMsg:
		if newM, cmd, handled := m.handleKeyMsg(msg); handled {
			return newM, cmd
		}

	case favoritesLoadedMsg:
		m.loadingFavorites = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.favorites = msg.favorites
		m.cursor = 0
		m.viewportStart = 0
		return m, m.updateFocusedCover()

	case historyLoadedMsg:
		m.loadingHistory = false
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.history = msg.history
		m.cursor = 0
		m.viewportStart = 0
		return m, m.updateFocusedCover()

	case searchInitMsg:
		if msg.err != nil {
			m.err = msg.err
			m.isSearching = false
			return m, nil
		}
		m.isSearching = true
		m.searchingProviders = m.activeProviderNames()
		return m, nil

	case searchTriggerMsg:
		// A request in flight means enter already started this search.
		if msg.query == m.currentQuery && len(strings.TrimSpace(msg.query)) >= 3 && m.cancelRequest == nil {
			return m, m.requestResults(resultsSearch, 1, false)
		}
		return m, nil

	case resultsMsg:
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

	case coverFoundMsg:
		return m.applyFoundCover(msg)

	case coverDebounceMsg:
		focused, ok := m.focusedManga()
		if ok && focused.ID == msg.mangaID && focused.CoverURL == msg.coverURL {
			if msg.coverURL == "" {
				return m, m.lookupCover(focused)
			}
			return m, fetchAndRenderCoverCmd(m.providerByName(focused.Provider), msg.mangaID, msg.coverURL, m.previewBox())
		}
		return m, nil

	case coverRenderedMsg:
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

	case coverPaintMsg:
		if msg.key == m.coverKey {
			return m, tea.Raw(m.coverSequence(msg.key))
		}
		return m, nil

	case rendererMsg:
		m.renderer = msg.renderer
		return m, m.updateFocusedCover()

	case noticeMsg:
		m.systemMsg = string(msg)
		return m, nil

	case exportNoticeMsg:
		m.flashMsg = string(msg)
		return m, nil

	case clearFlashMsg:
		m.flashMsg = ""
		return m, nil

	case storageSavedMsg:
		if msg.err != nil {
			m.flashMsg = fmt.Sprintf("Lỗi: %v", msg.err)
			return m, clearFlashAfter(3 * time.Second)
		}
		return m, nil

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.adjustViewport()
		coverCmd := m.updateFocusedCover()
		return m, coverCmd
	}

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

		// Any change makes in-flight results belong to an older request.
		m.cancelInFlight()
		m.pendingSeq++
		m.loadingMore = false
		m.appendBase = nil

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

func (m SearchModel) focusedManga() (manga models.Manga, ok bool) {
	switch m.view {
	case viewSources:
		return models.Manga{}, false
	case viewFavorites:
		indices := m.filteredFavIndices()
		if len(indices) > 0 && m.cursor < len(indices) {
			fav := m.favorites[indices[m.cursor]]
			return models.Manga{
				ID:       fav.MangaID,
				Title:    fav.Title,
				Provider: fav.Provider,
				CoverURL: fav.CoverURL,
			}, true
		}
		return models.Manga{}, false
	case viewHistory:
		indices := m.filteredHistoryIndices()
		if len(indices) > 0 && m.cursor < len(indices) {
			h := m.history[indices[m.cursor]]
			t := h.MangaTitle
			if t == "" {
				t = h.MangaID
			}
			return models.Manga{
				ID:       h.MangaID,
				Title:    t,
				Provider: h.Provider,
				CoverURL: h.CoverURL,
			}, true
		}
		return models.Manga{}, false
	}
	if m.cursor >= 0 && m.cursor < len(m.results) {
		return m.results[m.cursor], true
	}
	return models.Manga{}, false
}
