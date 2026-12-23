package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/export"
	"github.com/KabosuNeko/Futon/internal/storage"
)

const preloadTriggerOffset = 3

func (m ReaderModel) loadCurrentPage() (ReaderModel, []tea.Cmd) {
	if _, ok := m.getCached(m.currentIdx); ok {
		m.isLoading = false
		cmd := m.continueLoading()
		return m, []tea.Cmd{cmd}
	}
	if _, failed := m.failed[m.currentIdx]; failed {
		m.isLoading = false // show the page error instead of waiting
		return m, nil
	}
	m.isLoading = true
	if m.validCurrentImage() {
		return m, []tea.Cmd{m.renderCmd(m.currentIdx)}
	}
	return m, m.downloadFrom(m.currentIdx)
}

// canLeavePage reports whether page keys work: not while a downloaded page is
// being drawn, but a page still downloading must not hold the reader.
func (m ReaderModel) canLeavePage() bool {
	switch m.step {
	case stepDownload:
		return true
	case stepRead:
		return !m.isLoading || !m.validCurrentImage()
	}
	return false
}

// goToPage shows page idx, from its top.
func (m ReaderModel) goToPage(idx int) (ReaderModel, tea.Cmd) {
	m.step = stepRead
	m.currentIdx = idx
	m.scrollRow = 0
	m.window = windowFrame{} // it may show this page further down
	m, cmds := m.loadCurrentPage()
	return m, tea.Batch(append(cmds, m.saveHistoryCmd(idx), m.maybePreloadNext())...)
}

// handlePageInput edits the page number being typed. It reports false for
// keys that are not part of it.
func (m ReaderModel) handlePageInput(key string) (ReaderModel, tea.Cmd, bool) {
	if m.step != stepRead {
		return m, nil, false
	}
	if len(key) == 1 && key[0] >= '0' && key[0] <= '9' {
		if len(m.pageInput) < 4 {
			m.pageInput += key
		}
		return m, nil, true
	}
	if m.pageInput == "" {
		return m, nil, false
	}
	typed := m.pageInput
	m.pageInput = ""
	switch key {
	case "backspace":
		m.pageInput = typed[:len(typed)-1]
		return m, nil, true
	case "esc":
		return m, nil, true
	case "enter":
		page, _ := strconv.Atoi(typed) // digits only
		if page < 1 || page > m.total {
			m.flashMsg = fmt.Sprintf("Không có trang %s (chapter có 1-%d)", typed, m.total)
			return m, clearFlashAfter(2 * time.Second), true
		}
		m, cmd := m.goToPage(page - 1)
		return m, cmd, true
	}
	return m, nil, false
}

// saveHistoryCmd records page as the reading position of the open chapter.
// Before the page list loads, page is not known yet and saving it would reset
// the position to the first page.
func (m ReaderModel) saveHistoryCmd(page int) tea.Cmd {
	if m.total == 0 {
		return nil
	}
	return saveHistoryCmd(m.mangaID, m.mangaTitle, m.providerName(), m.coverURL, m.chapterID, m.chapterNumber, page, page == m.total-1)
}

func (m ReaderModel) providerName() string {
	if m.provider != nil {
		return m.provider.Name()
	}
	return ""
}

// exportReaderCBZCmd exports the open chapter, reusing the pages already
// downloaded when all of them are, and downloading the chapter otherwise (also
// when the reader shows reduced images: a CBZ keeps the originals).
func exportReaderCBZCmd(provider api.MangaProvider, chapterID, mangaTitle, label string, images [][]byte, urls []string) tea.Cmd {
	return func() tea.Msg {
		if api.HasReducedPages(provider) {
			path, err := exportChapterCBZ(context.Background(), provider, chapterID, mangaTitle, label, "")
			return cbzExportedMsg{path: path, err: err}
		}
		if len(images) == 0 || slices.ContainsFunc(images, func(img []byte) bool { return len(img) == 0 }) {
			var err error
			if images, err = api.DownloadChapterPages(context.Background(), provider, chapterID, urls); err != nil {
				return cbzExportedMsg{err: err}
			}
		}
		path, err := export.ExportImagesToCBZ(mangaTitle, label, images, "")
		return cbzExportedMsg{path: path, err: err}
	}
}

func (m ReaderModel) handleNextPage() (ReaderModel, tea.Cmd) {
	if !m.canLeavePage() {
		return m, nil
	}
	if m.currentIdx < m.total-1 {
		return m.goToPage(m.currentIdx + 1)
	} else if m.hasNextChapter() {
		return m.jumpChapter(1, 0)
	}
	return m, nil
}

func (m ReaderModel) handlePrevPage() (ReaderModel, tea.Cmd) {
	if !m.canLeavePage() {
		return m, nil
	}
	if m.currentIdx > 0 {
		return m.goToPage(m.currentIdx - 1)
	} else if m.hasPreviousChapter() {
		return m.jumpChapter(-1, -2)
	}
	return m, nil
}

// maybePreloadNext starts fetching the next chapter once the reader is within
// preloadTriggerOffset pages of the end. It is checked on every page change
// and when a chapter opens, so short chapters and resumes near the end
// (where the trigger page is skipped) still preload.
func (m *ReaderModel) maybePreloadNext() tea.Cmd {
	if m.isPreloadingNext || !m.hasNextChapter() || m.preloadedChapID != "" || m.total == 0 {
		return nil
	}
	if m.currentIdx < m.total-preloadTriggerOffset {
		return nil
	}
	nextID := m.allChapterIDs[m.chapterIndex+1]
	if m.preloadTried == nextID {
		return nil
	}
	m.isPreloadingNext = true
	m.preloadTried = nextID
	return preloadNextChapter(m.ctx, nextID, m.provider)
}

// retryPageList loads the page list again after it failed.
func (m ReaderModel) retryPageList() (ReaderModel, tea.Cmd) {
	m.step = stepFetchURLs
	m.err = nil
	return m, fetchPagesCmd(m.ctx, m.provider, m.chapterID)
}

// retryCurrentPage downloads a failed current page again.
func (m ReaderModel) retryCurrentPage() (ReaderModel, tea.Cmd) {
	if _, failed := m.failed[m.currentIdx]; !failed || m.currentIdx >= len(m.urls) {
		return m, nil
	}
	delete(m.failed, m.currentIdx)
	m.imageData[m.currentIdx] = nil
	m.downloading[m.currentIdx] = struct{}{}
	m.isLoading = true
	return m, downloadOne(m.ctx, m.provider, m.chapterID, m.urls, m.currentIdx)
}

// jumpChapter switches chapters immediately. startPage: 0 = first page,
// -2 = last page. The next chapter is applied without a fetch when preloaded.
func (m ReaderModel) jumpChapter(delta, startPage int) (ReaderModel, tea.Cmd) {
	if m.step == stepLoadingNext {
		return m, nil
	}
	target := m.chapterIndex + delta
	if target < 0 || target >= len(m.allChapterIDs) {
		return m, nil
	}

	saveCmd := m.saveHistoryCmd(m.currentIdx)
	targetID := m.allChapterIDs[target]

	if delta > 0 && m.preloadedChapID == targetID && len(m.preloadedURLs) > 0 {
		m.applyPreloadedChapter(targetID)
		return m, tea.Sequence(
			saveCmd,
			m.saveHistoryCmd(0),
			func() tea.Msg { return preloadTransitionReadyMsg{} },
		)
	}

	m.cancel()
	m.clearPreloaded()
	m.step = stepLoadingNext
	return m, tea.Sequence(
		saveCmd,
		m.clearScreenCmd(),
		chapterNavCmd(targetID, m.mangaID, m.mangaTitle, m.allChapterIDs, m.allChapterNumbers, target, startPage),
	)
}

func (m ReaderModel) handleMouseMsg(msg tea.MouseMsg) (ReaderModel, tea.Cmd) {
	if m.step != stepRead && m.step != stepDownload {
		return m, nil
	}
	mouse := msg.Mouse()
	switch mouse.Button {
	case tea.MouseWheelDown:
		if m.fitWidth {
			return m.scrollPage(1)
		}
		if m.step != stepRead || m.isLoading {
			return m, nil // one spin sends many events: do not run through unloaded pages
		}
		return m.handleNextPage()
	case tea.MouseWheelUp:
		if m.fitWidth {
			return m.scrollPage(-1)
		}
		if m.step != stepRead || m.isLoading {
			return m, nil
		}
		return m.handlePrevPage()
	case tea.MouseLeft:
		if _, ok := msg.(tea.MouseClickMsg); !ok {
			return m, nil
		}
		if mouse.X > m.width/2 {
			return m.handleNextPage()
		}
		return m.handlePrevPage()
	}
	return m, nil
}

func (m ReaderModel) handleKeyMsg(msg tea.KeyMsg) (ReaderModel, tea.Cmd) {
	m, cmd, handled := m.handlePageInput(msg.String())
	if handled {
		return m, cmd
	}
	switch msg.String() {
	case "ctrl+c":
		m.cancel()
		if m.mangaID == "" || m.chapterID == "" {
			return m, tea.Quit
		}
		return m, tea.Sequence(
			m.saveHistoryCmd(m.currentIdx),
			flushHistoryCmd(),
			tea.Quit,
		)

	case "esc":
		m.exited = true
		m.cancel()
		return m, tea.Sequence(
			m.saveHistoryCmd(m.currentIdx),
			flushHistoryCmd(),
			m.clearScreenCmd(),
			func() tea.Msg { return BackToChaptersMsg{} },
		)

	case "ctrl+e":
		if m.step == stepRead && m.total > 0 {
			m.flashMsg = fmt.Sprintf("Đang xuất CBZ %s...", export.ChapterTitle(m.chapterNumber))
			return m, exportReaderCBZCmd(m.provider, m.chapterID, m.mangaTitle, m.chapterNumber, slices.Clone(m.imageData), m.urls)
		}
		return m, nil

	case "ctrl+h":
		if m.step != stepRead || !m.validCurrentImage() {
			return m, nil
		}
		m.hideFooter = !m.hideFooter
		m.resetImageCache()
		m.isLoading = true
		hidden := m.hideFooter
		return m, tea.Batch(m.renderCmd(m.currentIdx), saveUserDataCmd(func(ud *storage.UserData) { ud.ReaderHideFooter = hidden }))

	case "ctrl+d":
		if m.step == stepRead && m.validCurrentImage() {
			m.flashMsg = "Đang lưu ảnh..."
			return m, saveImageCmd(m.provider, m.chapterID, m.imageData[m.currentIdx], m.mangaTitle, m.chapterNumber, m.currentIdx)
		}
		return m, nil

	case "r":
		switch m.step {
		case stepRead:
			return m.retryCurrentPage()
		case stepError:
			return m.retryPageList()
		}
		return m, nil

	case "right", "l":
		return m.handleNextPage()

	case "left", "h":
		return m.handlePrevPage()

	case "w":
		return m.toggleFitWidth()

	case "down", "space":
		// Plain arrows only scroll (webtoon mode); shift+arrows switch chapters.
		if m.fitWidth {
			return m.scrollPage(1)
		}
		return m, nil

	case "up":
		if m.fitWidth {
			return m.scrollPage(-1)
		}
		return m, nil

	case "shift+down", "j":
		return m.jumpChapter(1, 0)

	case "shift+up", "k":
		return m.jumpChapter(-1, 0)
	}
	return m, nil
}
