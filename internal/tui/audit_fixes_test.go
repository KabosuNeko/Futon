package tui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func TestLeavingBeforePagesLoadKeepsSavedPage(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const mangaID = "early-esc"
	if err := storage.SaveHistory(mangaID, "T", "", "", "c1", "1", 30); err != nil {
		t.Fatal(err)
	}
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEsc}, {Code: 'c', Mod: tea.ModCtrl}} {
		m := NewReaderModel(mangaID, "T", "c1", "1", []string{"c1"}, 0, -1, nil)
		_, cmd := m.Update(key)
		execCmd(cmd)
		if h, ok := storage.GetHistory(mangaID, ""); !ok || h.PageIndex != 30 {
			t.Errorf("%s before the page list loads: history = %+v, want page 30", key, h)
		}
	}
}

func TestLongMessagesKeepTheScreen(t *testing.T) {
	long := "Đã xuất CBZ: ~/Downloads/Futon/" + strings.Repeat("Tên truyện rất dài ", 12) + ".cbz"
	m := testSearchModel()
	m.results = []models.Manga{{ID: "1", Title: "Naruto"}}
	m.flashMsg = long
	c := NewChapterListModel("A", "Naruto", nil)
	c.flashMsg = long
	sys := testSearchModel()
	sys.results = m.results
	sys.systemMsg = long
	for name, view := range map[string]string{
		"search flash": m.View().Content, "chapter flash": c.View().Content, "system message": sys.View().Content,
	} {
		if !strings.Contains(view, "Naruto") {
			t.Errorf("%s: the message replaced the screen", name)
		}
	}
}

func TestEmptyFeedReloadsAfterFavorite(t *testing.T) {
	m, _ := sendApp(staleApp(t), ViewMangaMsg{MangaID: "A", ProviderName: "MangaDex"}, chaptersReadyMsg{}, BackToSearchMsg{})
	if !m.search.isSearching {
		t.Error("back on an empty feed, nothing is loading")
	}
	m, _ = sendApp(staleApp(t))
	m.search.results = []models.Manga{{ID: "1"}}
	m, _ = sendApp(m, ViewMangaMsg{MangaID: "A", ProviderName: "MangaDex"}, chaptersReadyMsg{}, BackToSearchMsg{})
	if m.search.isSearching || len(m.search.results) != 1 {
		t.Error("a feed with results must stay as it was")
	}
}

func TestEnterAfterEditingQueryDoesNotOpenOldResult(t *testing.T) {
	m := testSearchModel()
	m.input.SetValue("naruto")
	m.listMode, m.currentQuery = resultsSearch, "naruto"
	m.results = []models.Manga{{ID: "naruto"}}
	next, _ := m.Update(tea.KeyPressMsg{Text: "x", Code: 'x'})
	if view := next.View().Content; !strings.Contains(view, "Đang tìm") {
		t.Error("the screen must say that the new query is being searched")
	}
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := next.(SearchModel); got.listMode != resultsSearch || !got.isSearching || got.currentQuery != "narutox" {
		t.Errorf("enter did not search the new query: %q, searching %v", got.currentQuery, got.isSearching)
	}
}

func TestFailedSourcesAreListedInOrder(t *testing.T) {
	m := testSearchModel()
	m.results = []models.Manga{{ID: "1"}}
	m.providerErrors = map[string]string{"TruyenQQ": "x", "MangaDex": "x", "CuuTruyen": "x"}
	m.providerCounts = map[string]int{"TruyenQQ": 0, "MangaDex": 0, "CuuTruyen": 0, "BaoTangTruyen": 3}
	if got := m.headerNotice(); !strings.Contains(got, "CuuTruyen, MangaDex, TruyenQQ lỗi (1/4 nguồn)") {
		t.Errorf("notice = %q", got)
	}
}

func TestFeedIsNeverLeftBlank(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	press := func(m SearchModel, k tea.KeyPressMsg) SearchModel {
		next, _ := m.Update(k)
		return next.(SearchModel)
	}
	for _, input := range []string{"a", "/"} {
		m := testSearchModel()
		m.input.SetValue(input)
		if m = press(m, tea.KeyPressMsg{Code: tea.KeyBackspace}); !m.isSearching {
			t.Errorf("deleting %q left the feed blank", input)
		}
	}
	for _, command := range []string{"/lang en", "/lang", "/update"} {
		m := testSearchModel()
		m.input.SetValue(command)
		if m = press(m, tea.KeyPressMsg{Code: tea.KeyEnter}); !m.isSearching {
			t.Errorf("%s left the feed blank", command)
		}
	}
	m := testSearchModel()
	m.results = []models.Manga{{ID: "1"}}
	if m = press(m, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}); len(m.results) != 1 {
		t.Error("a space cleared the feed")
	}
}

func TestEnterBeforeDebounceSearchesOnce(t *testing.T) {
	m := testSearchModel()
	m.input.SetValue("na")
	next, _ := m.Update(tea.KeyPressMsg{Text: "r", Code: 'r'})
	next, _ = next.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	next, cmd := next.Update(searchTriggerMsg{query: "nar"})
	if cmd != nil || !next.(SearchModel).isSearching {
		t.Error("the debounce restarted the search that enter had started")
	}
}

func TestFailedSourcesNoticeFitsNarrowScreen(t *testing.T) {
	m := testSearchModel()
	m.width, m.height = 50, 30
	m.results = []models.Manga{{ID: "1", Title: "Naruto"}}
	m.providerErrors = map[string]string{"MangaDex": "x", "CuuTruyen": "x", "BaoTangTruyen": "x"}
	m.providerCounts = map[string]int{"MangaDex": 0, "CuuTruyen": 0, "BaoTangTruyen": 0, "TruyenQQ": 1}
	if !strings.Contains(m.View().Content, "Naruto") {
		t.Error("the warning replaced the screen")
	}
}

func TestCoverAlwaysFitsItsCard(t *testing.T) {
	coverFor := func(m SearchModel) coverRenderedMsg {
		box := m.previewBox()
		return coverRenderedMsg{mangaID: "1", coverURL: "u", box: box, rendered: imgrender.RenderedImage{
			EscapeSequence: "\x1bPq\x1b\\", WidthPx: box.cols * box.cellW, HeightPx: box.rows * box.cellH,
		}}
	}
	check := func(name string, m SearchModel) {
		t.Helper()
		view, layout := m.buildContent()
		if !layout.cover.draw {
			return
		}
		border := 0
		for i, line := range strings.Split(view, "\n") {
			if strings.Contains(line, "╰") {
				border = i + 1
			}
		}
		if last := layout.cover.imgRow + m.currentCover.HeightPx/m.previewBox().cellH - 1; last >= border {
			t.Errorf("%s: cover ends on row %d, card border is on row %d", name, last, border)
		}
	}
	for _, height := range []int{20, 21, 22, 24, 26, 30, 50} {
		m := testSearchModel()
		m.width, m.height = 100, height
		m.results = []models.Manga{{ID: "1", Title: "Naruto", CoverURL: "u"}}
		m.updateFocusedCover()
		show := func(msg tea.Msg) {
			next, _ := m.Update(msg)
			m = next.(SearchModel)
		}
		show(coverFor(m))
		if m.currentCover == nil {
			t.Fatalf("height %d: no cover", height)
		}
		check("fresh", m)

		// The /update result takes a row above the lists.
		show(noticeMsg("Đã là bản mới nhất."))
		check("with notice", m)
		show(coverFor(m))
		check("notice, rendered again", m)
		m.systemMsg = ""

		// The last snapshot reports a failed source: the warning takes rows.
		show(resultsMsg{Manga: m.results, ProviderCounts: map[string]int{"A": 1, "B": 0}, ProviderErrors: map[string]string{"B": "x"}})
		check("with warning", m)
		show(coverFor(m))
		if m.currentCover == nil {
			t.Errorf("height %d: the cover did not come back", height)
		}
		check("warning, rendered again", m)
	}

	m := testSearchModel()
	m.width, m.height = 160, 50
	m.results = []models.Manga{{ID: "1", CoverURL: "u"}}
	m.updateFocusedCover()
	big := coverFor(m)
	next, _ := m.Update(big)
	next, _ = next.Update(tea.WindowSizeMsg{Width: 100, Height: 26})
	next, _ = next.Update(big) // a render for the old size arrives late
	check("after resize", next.(SearchModel))
}

func TestJumpPrefersTheExactChapterNumber(t *testing.T) {
	m := NewChapterListModel("A", "T", nil)
	m.chapters = []models.Chapter{{Title: "Chương 1.5"}, {Title: "Chap 05"}, {Title: "Chương 15"}}
	if !m.jumpToChapter("5") || m.cursor != 1 {
		t.Errorf("5 jumped to %q", m.chapters[m.cursor].Title)
	}
}

func TestExportAllKeepsChaptersWithTheSameFileName(t *testing.T) {
	img := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01"))
	}))
	defer img.Close()
	t.Setenv("XDG_DOWNLOAD_DIR", t.TempDir())
	chapters := []models.Chapter{{Title: "A 1/2"}, {Title: "A 1-2"}, {Title: "a 1:2"}, {}, {}}
	msg := exportAllChaptersCmd(context.Background(), "m", urlProvider{urls: []string{img.URL}}, "T", chapters)().(batchExportMsg)
	dir := msg.destDir
	for !msg.final {
		msg = msg.next().(batchExportMsg)
	}
	files, err := os.ReadDir(dir)
	if err != nil || msg.done != len(chapters) || len(files) != len(chapters) {
		t.Errorf("done %d, files %v, %v; want %d", msg.done, files, err, len(chapters))
	}
}

func TestDeletingHistoryReportsAFailedWrite(t *testing.T) {
	home := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(home, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home) // the config folder cannot be created under a file
	t.Setenv("XDG_CONFIG_HOME", "")
	msg, ok := deleteHistoryCmd("x", "P")().(storageSavedMsg)
	if !ok || msg.err == nil {
		t.Errorf("delete result = %#v, want a storageSavedMsg with the error", msg)
	}
}

func TestExportFlashNamesTheChapterOnce(t *testing.T) {
	m := NewChapterListModel("m", "T", nil)
	m.chapters = []models.Chapter{{ID: "c", Title: "Chương 12"}}
	next, _ := m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	if flash := next.(ChapterListModel).flashMsg; !strings.Contains(flash, "Chương 12") || strings.Contains(flash, "Chapter Chương") {
		t.Errorf("flash = %q", flash)
	}
}
