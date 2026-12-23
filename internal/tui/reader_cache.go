package tui

import (
	"slices"

	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

const maxImageCache = 20

func (m *ReaderModel) setCached(idx int, img imgrender.RenderedImage) {
	m.imageCache[idx] = img

	m.cacheOrder = slices.DeleteFunc(m.cacheOrder, func(v int) bool { return v == idx })
	m.cacheOrder = append(m.cacheOrder, idx)

	for len(m.cacheOrder) > maxImageCache {
		oldest := m.cacheOrder[0]
		m.cacheOrder = m.cacheOrder[1:]
		delete(m.imageCache, oldest)
	}
}

func (m *ReaderModel) getCached(idx int) (imgrender.RenderedImage, bool) {
	img, ok := m.imageCache[idx]
	if !ok {
		return imgrender.RenderedImage{}, false
	}
	m.cacheOrder = slices.DeleteFunc(m.cacheOrder, func(v int) bool { return v == idx })
	m.cacheOrder = append(m.cacheOrder, idx)
	return img, true
}

// resetImageCache drops every rendered page, e.g. after a resize or a layout
// toggle changes the target image size.
func (m *ReaderModel) resetImageCache() {
	m.imageCache = make(map[int]imgrender.RenderedImage)
	m.cacheOrder = nil
	m.renderGen++
	m.rendering = make(map[int]struct{})
	m.scaled = nil
	m.nextScaled = nil
	m.window = windowFrame{}
}
