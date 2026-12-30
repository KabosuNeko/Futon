package tui

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/storage"
)

// chapterPages serves the same number of pages for every chapter.
type chapterPages struct {
	urlProvider
	base  string
	pages int
}

func (p chapterPages) FetchPages(_ context.Context, chapterID string) ([]string, error) {
	var urls []string
	for i := range p.pages {
		urls = append(urls, fmt.Sprintf("%s/%s/%d", p.base, chapterID, i))
	}
	return urls, nil
}

func TestNextChapterOpensFromThePreload(t *testing.T) {
	tests := []struct {
		name     string
		key      string
		pages    int
		from     int // page of c1 on screen
		chapters []string
		read     []string // chapters marked read once c2 is open
		fetched  []string // requests left to make for c2 and c3
	}{
		{"next page on the last page", "right", 3, 2, []string{"c1", "c2", "c3"}, []string{"c1"}, []string{"/c2/2", "/c3/0", "/c3/1"}},
		{"chapter key before the end", "j", 3, 0, []string{"c1", "c2", "c3"}, []string{}, []string{"/c2/2", "/c3/0", "/c3/1"}},
		{"into the last chapter", "right", 3, 2, []string{"c1", "c2"}, []string{"c1"}, []string{"/c2/2"}},
		{"into a one page chapter", "right", 1, 0, []string{"c1", "c2"}, []string{"c1", "c2"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("FUTON_RENDERER", "kitty")
			page := tinyPNG(t)
			var mu sync.Mutex
			var requests []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				requests = append(requests, r.URL.Path)
				mu.Unlock()
				w.Write(append(bytes.Clone(page), r.URL.Path...)) // the decoder ignores the tail
			}))
			defer srv.Close()

			mangaID := t.TempDir() // new in every run: history stays in memory
			m := NewReaderModel(mangaID, "Title", "c1", "1", tt.chapters, 0, tt.from, chapterPages{base: srv.URL, pages: tt.pages})
			m.allChapterNumbers = []string{"1", "2", "3"}[:len(tt.chapters)]
			m.loadPages(make([]string, tt.pages))
			m.step, m.currentIdx = stepRead, tt.from
			for i := range m.imageData {
				m.imageData[i] = page
			}
			for _, msg := range collectMessages(m.maybePreloadNext()) {
				m, _ = m.update(msg)
			}
			if m.preloadedChapID != "c2" {
				t.Fatalf("preloaded %q, want c2", m.preloadedChapID)
			}
			requests = nil

			m, cmd := m.update(key(tt.key))
			msgs := collectMessages(cmd)
			if !slices.Equal(msgs, []tea.Msg{preloadTransitionReadyMsg{}}) {
				t.Fatalf("messages = %+v, want only the transition", msgs)
			}
			m, cmd = m.update(msgs[0])
			for _, msg := range collectMessages(cmd) {
				m, _ = m.update(msg)
			}

			if m.chapterID != "c2" || m.chapterNumber != "2" || m.currentIdx != 0 {
				t.Errorf("opened chapter %s (%s) at page index %d, want c2 (2) at 0", m.chapterID, m.chapterNumber, m.currentIdx)
			}
			for i, data := range m.imageData {
				if want := fmt.Sprintf("/c2/%d", i); !strings.HasSuffix(string(data), want) {
					t.Errorf("page index %d does not hold %s", i, want)
				}
			}
			if img, ok := m.getCached(0); !ok || img.EscapeSequence == "" || !strings.Contains(m.frameContent(), img.EscapeSequence) {
				t.Error("the first page is not on screen")
			}
			slices.Sort(requests)
			if !slices.Equal(requests, tt.fetched) {
				t.Errorf("requests = %v, want %v", requests, tt.fetched)
			}

			h, ok := storage.GetHistory(mangaID, "Stub")
			if !ok {
				t.Fatal("no history saved")
			}
			if h.ChapterID != "c2" || h.ChapterNumber != "2" || h.PageIndex != 0 || !slices.Equal(h.ReadChapters, tt.read) {
				t.Errorf("history = %+v, want c2 at page index 0 with %v read", *h, tt.read)
			}
		})
	}
}
