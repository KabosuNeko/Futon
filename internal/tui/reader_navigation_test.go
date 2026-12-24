package tui

import (
	"testing"

	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func TestBuildDownloadOrderStartsAtCurrentPage(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.total = 5

	order := m.buildDownloadOrder(2)
	want := []int{2, 3, 4, 0, 1}
	if len(order) != len(want) {
		t.Fatalf("expected order length %d, got %d", len(want), len(order))
	}
	for i, v := range want {
		if order[i] != v {
			t.Errorf("order[%d] = %d, want %d", i, order[i], v)
		}
	}
}

func TestNextRenderIndexSkipsCachedAndEmpty(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.total = 5
	m.currentIdx = 0
	m.imageData = [][]byte{nil, {1}, nil, {2}, nil}
	m.imageCache = map[int]imgrender.RenderedImage{1: {WidthPx: 1}}

	if got := m.nextRenderIndex(); got != 3 {
		t.Errorf("expected nextRenderIndex 3, got %d", got)
	}
}

func TestApplyPreloadedChapterResetsState(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", []string{"c1", "c2"}, 0, -1, nil)
	m.preloadedChapID = "c2"
	m.preloadedURLs = []string{"u1", "u2"}
	m.preloadedImages = [][]byte{{1}, {2}}

	m.applyPreloadedChapter("c2")

	if m.chapterID != "c2" {
		t.Errorf("expected chapterID c2, got %s", m.chapterID)
	}
	if m.chapterIndex != 1 {
		t.Errorf("expected chapterIndex 1, got %d", m.chapterIndex)
	}
	if m.total != 2 {
		t.Errorf("expected total 2, got %d", m.total)
	}
	if len(m.imageData) != 2 || len(m.imageData[0]) != 1 {
		t.Errorf("expected preloaded images copied")
	}
	if m.preloadedChapID != "" {
		t.Errorf("expected preloaded state cleared")
	}
	if m.step != stepRead {
		t.Errorf("step = %v, want the preloaded page to be shown", m.step)
	}
}
