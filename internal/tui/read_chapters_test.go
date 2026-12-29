package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
)

func TestOnlyTheLastPageMarksAChapterRead(t *testing.T) {
	m := NewReaderModel("read-m", "T", "c1", "1", []string{"c1"}, 0, 0, nil)
	m.saveHistoryCmd(0) // no page list yet: nothing to save
	m.loadPages(make([]string, 3))
	m.saveHistoryCmd(1)()
	if h, _ := storage.GetHistory("read-m", ""); h == nil || len(h.ReadChapters) != 0 {
		t.Fatalf("history on page 2 of 3 = %+v, want nothing read", h)
	}
	m.saveHistoryCmd(2)()
	if h, _ := storage.GetHistory("read-m", ""); !slices.Equal(h.ReadChapters, []string{"c1"}) {
		t.Errorf("history on the last page = %+v, want c1 read", h)
	}
}

func TestSkippedChaptersAreNotMarkedRead(t *testing.T) {
	m := NewChapterListModel("m", "T", nil)
	m.setSize(100, 30)
	m.loading = false
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		m.chapters = append(m.chapters, models.Chapter{ID: "c" + n, Number: n, Title: "T" + n})
	}
	m.history = &storage.ReadHistory{ChapterID: "c5", ReadBefore: "c2", ReadChapters: []string{"c4"}}
	view := m.View().Content
	for n, read := range map[string]bool{"1": true, "2": false, "3": false, "4": true, "5": false} {
		if got := strings.Contains(view, "✓ Ch. "+n); got != read {
			t.Errorf("chapter %s marked read = %v, want %v", n, got, read)
		}
	}
}

func TestContinueReadingOpensTheNewestManga(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	entries, err := storage.LoadAllHistory()
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries { // left by other tests
		_ = storage.DeleteHistory(e.MangaID, e.Provider)
	}
	if _, found, err := NewAppModel("dev").ContinueReading(); found || err != nil {
		t.Fatalf("without history: found=%v err=%v", found, err)
	}
	// Read long ago in another window. The ID is new in every run: an entry
	// that was deleted does not come back from the file.
	old := fmt.Sprintf(`[{"manga_id":%q,"provider":"MangaDex","chapter_id":"o1","updated_at":1}]`, home)
	dir, err := storage.ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "history.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := storage.FlushHistory(); err != nil {
		t.Fatal(err)
	}
	_ = storage.SaveHistory("/new", "New", "TruyenQQ", "", "n4", "4", 7)
	if entries, _ := storage.LoadAllHistory(); len(entries) != 2 {
		t.Fatalf("history = %+v, want both entries", entries)
	}

	app, found, err := NewAppModel("dev").ContinueReading()
	if !found || err != nil {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if app.state != stateChapters || app.chapter.mangaID != "/new" || app.chapter.resumeChapterID != "n4" || app.chapter.provider.Name() != "TruyenQQ" || app.startCmd == nil {
		t.Errorf("state=%v manga=%q resume=%q source=%s", app.state, app.chapter.mangaID, app.chapter.resumeChapterID, app.chapter.provider.Name())
	}
}
