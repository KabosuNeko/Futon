package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

// coverPaintDelay lets the renderer draw the view that reserves the preview
// area before the cover is drawn on it: a tea.Raw may be written before or
// after the view of the same update, and a resize erases the whole screen.
const coverPaintDelay = 30 * time.Millisecond

type coverPaintMsg struct{ key coverPaintKey }

// coverPaintState computes the cover paint key for the current state.
func (m SearchModel) coverPaintState() coverPaintKey {
	_, layout := m.buildContent()
	return layout.cover
}

// clearCoverCmd removes the preview cover from the terminal and invalidates any
// pending paint so the image does not ghost over the next screen. It is emitted
// before the state switches away from search; the clear must land while the
// search view is still the renderer's buffer, otherwise it could erase cells of
// the screen that replaces it.
func (m *SearchModel) clearCoverCmd() tea.Cmd {
	key := m.coverPaintState()
	key.draw = false
	m.coverKey = coverPaintKey{}
	return tea.Raw(m.coverSequence(key))
}

// repaintCoverCmd forces the preview cover to be painted again. The reader
// deletes every terminal image when it exits, so a cover on screen before must
// be redrawn when the search screen comes back.
func (m *SearchModel) repaintCoverCmd() tea.Cmd {
	key := m.coverPaintState()
	m.coverKey = key
	return tea.Tick(coverPaintDelay, func(time.Time) tea.Msg {
		return coverPaintMsg{key: key}
	})
}

// setCover records the rendered preview cover and bumps coverGen so the
// out-of-band cover paint is re-emitted.
func (m *SearchModel) setCover(img *imgrender.RenderedImage) {
	if m.currentCover == img {
		return
	}
	m.currentCover = img
	m.coverGen++
}

func (m *SearchModel) updateFocusedCover() tea.Cmd {
	box := m.previewBox()
	sameBox := box == m.currentCoverBox
	m.currentCoverBox = box
	focused, ok := m.focusedManga()
	id := focused.Provider + "\x00" + focused.ID
	if _, none := m.renderer.(imgrender.None); none {
		ok = false // nothing to show a cover with
	}
	if ok && focused.CoverURL == "" && m.canLookupCover(focused) {
		// Debounced like a cover fetch: scrolling past entries must not send
		// a page request for each of them.
		m.setCover(nil)
		m.currentCoverID = id
		m.coverLoading = true
		return debounceCover(focused.ID, "", 150*time.Millisecond)
	}
	if !ok || focused.CoverURL == "" {
		m.setCover(nil)
		m.currentCoverID = ""
		m.coverLoading = false
		return nil
	}
	if sameBox && m.currentCoverID == id && (m.currentCover != nil || m.coverLoading) {
		return nil
	}
	m.currentCoverID = id
	if img, cached := m.coverCache[coverCacheKey{focused.CoverURL, box}]; cached {
		m.setCover(&img)
		m.coverLoading = false
		return nil
	}
	m.setCover(nil)
	m.coverLoading = true
	return debounceCover(focused.ID, focused.CoverURL, 150*time.Millisecond)
}

// canLookupCover reports whether focused is a fav/his entry whose cover was
// not looked up yet this session.
func (m SearchModel) canLookupCover(focused models.Manga) bool {
	return (m.view == viewFavorites || m.view == viewHistory) && !m.coverLookups[focused.Provider+"\x00"+focused.ID]
}

// lookupCover asks the source for focused's cover, once per session.
func (m *SearchModel) lookupCover(focused models.Manga) tea.Cmd {
	if m.coverLookups == nil {
		m.coverLookups = make(map[string]bool)
	}
	m.coverLookups[focused.Provider+"\x00"+focused.ID] = true
	m.coverLoading = true
	return lookupCoverCmd(m.providerByName(focused.Provider), focused.ID, focused.Provider)
}

// coverFoundMsg carries the cover looked up for a fav/his entry saved without one.
type coverFoundMsg struct {
	mangaID, provider, url string
	err                    error
}

func lookupCoverCmd(p api.MangaProvider, mangaID, provider string) tea.Cmd {
	return func() tea.Msg {
		url, err := api.LookupCover(context.Background(), p, mangaID)
		return coverFoundMsg{mangaID: mangaID, provider: provider, url: url, err: err}
	}
}

// applyFoundCover stores a looked-up cover in the lists and on disk, then
// shows it if its entry is still focused.
func (m SearchModel) applyFoundCover(msg coverFoundMsg) (SearchModel, tea.Cmd) {
	// The flag belongs to the focused entry, which may be another one by now.
	if msg.provider+"\x00"+msg.mangaID == m.currentCoverID {
		m.coverLoading = false
	}
	if msg.err != nil {
		return m, m.updateFocusedCover()
	}
	for i, f := range m.favorites {
		if f.MangaID == msg.mangaID && f.Provider == msg.provider {
			m.favorites[i].CoverURL = msg.url
		}
	}
	for i, h := range m.history {
		if h.MangaID == msg.mangaID && h.Provider == msg.provider {
			m.history[i].CoverURL = msg.url
		}
	}
	return m, tea.Batch(saveFoundCoverCmd(msg.mangaID, msg.provider, msg.url), m.updateFocusedCover())
}

type coverDebounceMsg struct {
	mangaID  string
	coverURL string
}

type coverRenderedMsg struct {
	mangaID  string
	coverURL string
	box      coverBox
	rendered imgrender.RenderedImage
	err      error
}

func debounceCover(mangaID, coverURL string, delay time.Duration) tea.Cmd {
	return tea.Tick(delay, func(time.Time) tea.Msg {
		return coverDebounceMsg{
			mangaID:  mangaID,
			coverURL: coverURL,
		}
	})
}

func fetchAndRenderCoverCmd(provider api.MangaProvider, mangaID, coverURL string, box coverBox) tea.Cmd {
	return func() tea.Msg {
		data, err := api.FetchCover(context.Background(), provider, coverURL)
		if err != nil {
			return coverRenderedMsg{mangaID: mangaID, coverURL: coverURL, err: err}
		}
		rendered, err := imgrender.RenderInBox(box.renderer, data, box.cols, box.rows)
		if err != nil {
			return coverRenderedMsg{mangaID: mangaID, coverURL: coverURL, err: err}
		}
		return coverRenderedMsg{
			mangaID:  mangaID,
			coverURL: coverURL,
			box:      box,
			rendered: rendered,
		}
	}
}

// coverPaintKey captures everything that determines the out-of-band cover
// paint: the pane geometry, whether an image is drawn, and a generation
// counter bumped whenever the cover changes.
type coverPaintKey struct {
	gen       int
	isSplit   bool
	draw      bool
	clearFrom int
	clearTo   int
	eraseCol  int
	eraseW    int
	imgRow    int
	imgCol    int
}

// sameCoverArea reports whether two paint keys cover the same screen cells.
func sameCoverArea(a, b coverPaintKey) bool {
	return a.isSplit == b.isSplit && a.clearFrom == b.clearFrom && a.clearTo == b.clearTo &&
		a.eraseCol == b.eraseCol && a.eraseW == b.eraseW
}

// coverSequence erases the preview area and draws the cover on it, or again
// the status line that the erase removed, leaving the cursor where it was.
func (m SearchModel) coverSequence(key coverPaintKey) string {
	deleteAll := m.renderer.Clear()
	if !key.isSplit {
		return deleteAll
	}

	var clearSeq strings.Builder
	clearSeq.WriteString(deleteAll)
	for r := key.clearFrom; r <= key.clearTo; r++ {
		clearSeq.WriteString(fmt.Sprintf("\x1b[%d;%dH\x1b[%dX", r, key.eraseCol, key.eraseW))
	}

	content := m.coverStatus()
	if key.draw {
		content = m.currentCover.EscapeSequence
	}
	return fmt.Sprintf("\x1b[s%s\x1b[%d;%dH%s\x1b[u", clearSeq.String(), key.imgRow, key.imgCol, content)
}

// coverBox is the room for the cover in the preview card, in cells, and the
// cell size in pixels: a cover rendered for one box, or by another renderer,
// does not fit.
type coverBox struct {
	cols, rows, cellW, cellH int
	renderer                 imgrender.Renderer
}

func (m SearchModel) previewBox() coverBox {
	if m.width < 80 {
		return coverBox{}
	}
	cellW, cellH := imgrender.CellSize()
	return coverBox{
		cols: max(12, m.previewPaneWidth()-8),
		// From the cover's row down, less a spare row and the border.
		rows:  max(1, min(14, m.cardHeight()-previewImageRowOffset-2)),
		cellW: cellW,
		cellH: cellH,

		renderer: m.renderer,
	}
}

type coverCacheKey struct {
	url string
	box coverBox
}
