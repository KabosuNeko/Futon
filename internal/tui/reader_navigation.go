package tui

import (
	"context"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
)

func (m ReaderModel) hasNextChapter() bool {
	return m.chapterIndex+1 < len(m.allChapterIDs)
}

func (m ReaderModel) hasPreviousChapter() bool {
	return m.chapterIndex > 0
}

func (m ReaderModel) validCurrentImage() bool {
	return m.currentIdx >= 0 && m.currentIdx < len(m.imageData) && len(m.imageData[m.currentIdx]) > 0
}

func (m *ReaderModel) scheduleDownloads() []tea.Cmd {
	if m.step == stepError {
		return nil
	}
	var cmds []tea.Cmd
	for len(m.downloading) < api.MaxConcurrentPageDownloads && m.downloadPos < len(m.downloadOrder) {
		idx := m.downloadOrder[m.downloadPos]
		m.downloadPos++
		// The order is rebuilt when the reader jumps ahead.
		if _, running := m.downloading[idx]; running || m.failed[idx] != nil || len(m.imageData[idx]) > 0 {
			continue
		}
		m.downloading[idx] = struct{}{}
		cmds = append(cmds, downloadOne(m.ctx, m.provider, m.chapterID, m.urls, idx))
	}
	return cmds
}

// downloadFrom makes page idx the next one to download.
func (m *ReaderModel) downloadFrom(idx int) []tea.Cmd {
	m.downloadOrder = m.buildDownloadOrder(idx)
	m.downloadPos = 0
	return m.scheduleDownloads()
}

// buildDownloadOrder takes the current page first, then the pages after it,
// then the ones before.
func (m ReaderModel) buildDownloadOrder(startIdx int) []int {
	order := make([]int, 0, m.total)
	order = append(order, startIdx)
	for i := startIdx + 1; i < m.total; i++ {
		order = append(order, i)
	}
	for i := 0; i < startIdx; i++ {
		order = append(order, i)
	}
	return order
}

// preloadPageLimit controls how many pages ahead of the current page are
// pre-rendered into the image cache. A small window prevents the infinite
// render loop that occurs when nextRenderIndex scans the entire chapter
// and re-renders cache-evicted pages endlessly.
const preloadPageLimit = 3

func (m ReaderModel) nextRenderIndex() int {
	start := m.currentIdx + 1
	limit := preloadPageLimit
	if m.fitWidth {
		limit = 1 // only the next page keeps its scaled copy, needed to scroll
	}
	end := m.currentIdx + limit + 1
	if end > m.total {
		end = m.total
	}
	for i := start; i < end && i < len(m.imageData); i++ {
		_, cached := m.imageCache[i]
		_, running := m.rendering[i]
		if !cached && !running && m.failed[i] == nil && len(m.imageData[i]) > 0 {
			return i
		}
	}
	return -1
}

// applyPreloadedChapter opens the preloaded next chapter without fetching it again.
func (m *ReaderModel) applyPreloadedChapter(nextID string) {
	m.cancel()
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.chapterID = nextID
	m.chapterIndex++
	if m.chapterIndex >= 0 && m.chapterIndex < len(m.allChapterNumbers) {
		m.chapterNumber = m.allChapterNumbers[m.chapterIndex]
	}
	m.loadPages(m.preloadedURLs)
	copy(m.imageData, m.preloadedImages)
	m.downloaded = len(m.preloadedImages)
	m.downloadPos = m.downloaded
	m.downloadOrder = m.buildDownloadOrder(0)
	if m.downloaded > 0 {
		m.step = stepRead
	} else {
		m.step = stepDownload
	}
	m.clearPreloaded()
}

// loadPages makes urls the pages of the open chapter, none downloaded yet.
func (m *ReaderModel) loadPages(urls []string) {
	m.urls = urls
	m.total = len(urls)
	m.imageData = make([][]byte, m.total)
	m.resetImageCache()
	m.downloading = make(map[int]struct{})
	m.failed = make(map[int]error)
	m.downloaded = 0
	m.downloadPos = 0
	m.currentIdx = 0
	m.scrollRow = 0
}

func (m *ReaderModel) clearPreloaded() {
	m.preloadedChapID = ""
	m.preloadedURLs = nil
	m.preloadedImages = nil
	m.isPreloadingNext = false
}
