package tui

import (
	"testing"

	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func TestImageCacheLRUDiscardsOldest(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)

	for i := 0; i < maxImageCache+5; i++ {
		m.setCached(i, imgrender.RenderedImage{WidthPx: i, HeightPx: i})
	}

	if len(m.imageCache) != maxImageCache {
		t.Errorf("expected cache size %d, got %d", maxImageCache, len(m.imageCache))
	}
	// Oldest entries should have been evicted.
	for i := 0; i < 5; i++ {
		if _, ok := m.imageCache[i]; ok {
			t.Errorf("expected entry %d to be evicted", i)
		}
	}
	// Newest entries should still be present.
	for i := maxImageCache + 4; i >= maxImageCache; i-- {
		if _, ok := m.imageCache[i]; !ok {
			t.Errorf("expected entry %d to be cached", i)
		}
	}
}
