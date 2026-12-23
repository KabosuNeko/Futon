package tui

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
)

func TestManualUpdateCheckOnlyReports(t *testing.T) {
	m := NewAppModel("v1.0.0")
	m.state = stateSearch

	updated, cmd := m.Update(UpdateCheckedMsg{Available: true, Version: "v9.9.9"})
	app := updated.(AppModel)
	if cmd != nil {
		t.Fatal("an available update must not start installing from the TUI")
	}
	if app.state != stateSearch || !strings.Contains(app.search.systemMsg, "futon update") {
		t.Errorf("state=%v msg=%q, want a hint to run `futon update`", app.state, app.search.systemMsg)
	}
}

func TestCtrlUNoLongerTriggersUpdate(t *testing.T) {
	m := NewAppModel("v1.0.0")
	m.updateAvailable = true
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	app := updated.(AppModel)
	if app.state != stateSearch || app.search.systemMsg != "" {
		t.Errorf("ctrl+u changed state=%v msg=%q; in-app install was removed", app.state, app.search.systemMsg)
	}
}

func TestNewScreensGetKnownTerminalSize(t *testing.T) {
	app := NewAppModel("dev")
	updated, _ := app.Update(tea.WindowSizeMsg{Width: 150, Height: 50})
	app = updated.(AppModel)

	updated, _ = app.Update(ViewMangaMsg{MangaID: "m", Title: "T", ProviderName: "MangaDex"})
	app = updated.(AppModel)
	if app.chapter.width != 150 || app.chapter.height != 50 {
		t.Errorf("chapter list size = %dx%d, want 150x50", app.chapter.width, app.chapter.height)
	}
}

func TestRemovedSourceIsReportedNotRemapped(t *testing.T) {
	app := NewAppModel("dev")
	app.search.results = []models.Manga{{ID: "1"}} // an empty feed would reload here
	updated, _ := app.Update(ViewMangaMsg{MangaID: "one-piece", Title: "One Piece", ProviderName: "OTruyen"})
	app = updated.(AppModel)
	if app.state != stateSearch || app.chapter.mangaID != "" {
		t.Fatal("a manga from a removed source must not open with another provider")
	}
	if !strings.Contains(app.search.systemMsg, "OTruyen không còn được hỗ trợ") {
		t.Errorf("systemMsg = %q", app.search.systemMsg)
	}

	// Legacy entries without a provider still open with the first source.
	updated, cmd := app.Update(ViewMangaMsg{MangaID: "x", Title: "X"})
	if cmd == nil {
		t.Error("provider-less legacy entry no longer opens")
	}
	_ = updated
}

func TestMigrateLegacyEntryFoldsTruyenGGIntoTruyenQQ(t *testing.T) {
	cases := []struct{ provider, manga, chapter, wantP, wantM, wantC string }{
		{"TruyenGG", "https://truyenggvn.com/truyen-tranh/futari-bus-22373", "https://truyenggvn.com/truyen-tranh/futari-bus-22373-chap-1.html",
			"TruyenQQ", "/truyen-tranh/futari-bus-22373", "/truyen-tranh/futari-bus-22373-chap-1"},
		{"TruyenQQ", "https://truyenqqko.com/truyen-tranh/x-1", "https://truyenqqko.com/truyen-tranh/x-1-chap-2",
			"TruyenQQ", "/truyen-tranh/x-1", "/truyen-tranh/x-1-chap-2"},
		{"FoxTruyen", "fox-id", "fox-ch", "FoxTruyen", "fox-id", "fox-ch"},
		{"MangaDex", "uuid", "ch-uuid", "MangaDex", "uuid", "ch-uuid"},
	}
	for _, c := range cases {
		p, m, ch := migrateLegacyEntry(c.provider, c.manga, c.chapter)
		if p != c.wantP || m != c.wantM || ch != c.wantC {
			t.Errorf("migrate(%s) = %s %s %s, want %s %s %s", c.provider, p, m, ch, c.wantP, c.wantM, c.wantC)
		}
	}
}

func TestMergedSourceNameOpensSuccessor(t *testing.T) {
	app := NewAppModel("dev")
	if p, ok := app.findProvider("TruyenGG"); !ok || p.Name() != "TruyenQQ" {
		t.Errorf("TruyenGG resolved to %v, %v; want TruyenQQ", p, ok)
	}
}

func TestHistoryEntryOpensStraightIntoReader(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := storage.SaveHistory("m1", "T", "", "", "c2", "2", 4); err != nil {
		t.Fatal(err)
	}

	m := NewChapterListModel("m1", "T", nil)
	m.resumeChapterID = "c2"
	updated, cmd := m.Update(chaptersLoadedMsg{MangaID: "m1", Chapters: []models.Chapter{{ID: "c1", Number: "1"}, {ID: "c2", Number: "2"}}})
	if cmd == nil {
		t.Fatal("history resume did not open the reader")
	}
	msg, ok := cmd().(ViewChapterMsg)
	if !ok || msg.ChapterID != "c2" || msg.StartPageIndex != -1 {
		t.Fatalf("got %#v, want ViewChapterMsg for c2 resuming the saved page", msg)
	}
	if updated.(ChapterListModel).resumeChapterID != "" {
		t.Error("resume must only happen once (esc from the reader returns to the list)")
	}
}

func TestHistoryResumeFallsBackToListWhenChapterGone(t *testing.T) {
	m := NewChapterListModel("m1", "T", nil)
	m.resumeChapterID = "removed"
	if _, cmd := m.Update(chaptersLoadedMsg{MangaID: "m1", Chapters: []models.Chapter{{ID: "c1"}}}); cmd != nil {
		t.Error("a missing chapter must leave the user on the chapter list")
	}
}

func TestCoverURLReachesFavoritesAndHistory(t *testing.T) {
	app := NewAppModel("dev")
	updated, _ := app.Update(ViewMangaMsg{MangaID: "m", Title: "T", ProviderName: "MangaDex", CoverURL: "https://x/c.jpg"})
	app = updated.(AppModel)
	if app.chapter.coverURL != "https://x/c.jpg" {
		t.Fatalf("chapter list cover = %q; ctrl+f would save no cover", app.chapter.coverURL)
	}
	updated, _ = app.Update(ViewChapterMsg{MangaID: "m", MangaTitle: "T", ChapterID: "c1", AllChapterIDs: []string{"c1"}})
	if got := updated.(AppModel).reader.coverURL; got != "https://x/c.jpg" {
		t.Errorf("reader cover = %q; history would save no cover", got)
	}
}

func TestUpdateHintsOfAPackagedCopy(t *testing.T) {
	bin := t.TempDir()
	log := filepath.Join(bin, "log")
	if err := os.WriteFile(filepath.Join(bin, "pacman"), []byte("#!/bin/sh\necho x >> \""+log+"\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"tag_name":"v9.9.9"}`)), Request: r}, nil
	})
	check := func(where, text string) {
		t.Helper()
		if !strings.Contains(text, "pacman -Syu") || strings.Contains(text, "futon update") {
			t.Errorf("%s = %q, want the package manager and not futon update", where, text)
		}
	}

	m := NewAppModel("dev")
	updated, cmd := m.Update(RequestUpdateMsg{})
	if cmd != nil {
		updated, _ = updated.Update(cmd())
	}
	check("dev notice", updated.(AppModel).search.systemMsg)

	updated, _ = NewAppModel("1.0.0").Update(checkUpdateForManualCmd("1.0.0")())
	check("/update notice", updated.(AppModel).search.systemMsg)

	updated, _ = NewAppModel("1.0.0").Update(checkForUpdateCmd("1.0.0")())
	asked, _ := os.ReadFile(log)
	for range 3 {
		view := updated.View().Content
		check("banner", view[strings.LastIndex(view, "\n")+1:])
	}
	if again, _ := os.ReadFile(log); len(again) != len(asked) {
		t.Error("drawing the screen asks pacman again")
	}
}

func TestUpdateHintsOfAnOwnBuild(t *testing.T) {
	t.Setenv("PATH", t.TempDir()) // no package manager
	m := NewAppModel("dev")
	updated, cmd := m.Update(RequestUpdateMsg{})
	if cmd != nil {
		if msg := cmd(); msg != nil {
			updated, _ = updated.Update(msg)
		}
	}
	if got := updated.(AppModel).search.systemMsg; got != "Bản dev (build từ source): chạy `futon update` để cài bản release mới nhất." {
		t.Errorf("notice = %q", got)
	}
}
