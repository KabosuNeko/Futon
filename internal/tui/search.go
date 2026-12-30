package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

var filterStatusOptions = []string{
	api.StatusAll:       "Tất cả",
	api.StatusOngoing:   "Đang tiến hành",
	api.StatusCompleted: "Đã hoàn thành",
}
var filterSortOptions = []string{
	api.SortUpdated:      "Mới cập nhật",
	api.SortPopular:      "Độ phổ biến",
	api.SortRating:       "Đánh giá cao",
	api.SortAlphabetical: "Tên (A-Z)",
}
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
	coverLookups map[string]bool
	currentCover *imgrender.RenderedImage
	// currentCoverID is the source and ID of the manga the cover belongs to.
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
		return m.handleFavoritesLoaded(msg)

	case historyLoadedMsg:
		return m.handleHistoryLoaded(msg)

	case searchInitMsg:
		return m.handleSearchInit(msg)

	case searchTriggerMsg:
		return m.handleSearchTrigger(msg)

	case resultsMsg:
		return m.handleResults(msg)

	case coverFoundMsg:
		return m.applyFoundCover(msg)

	case coverDebounceMsg:
		return m.handleCoverDebounce(msg)

	case coverRenderedMsg:
		return m.handleCoverRendered(msg)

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
		return m.handleWindowSize(msg)
	}

	return m.handleInput(msg)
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
