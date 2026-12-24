package tui

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

func TestSearchClickAccountsForSystemMessage(t *testing.T) {
	m := testSearchModel()
	m.width, m.height = 100, 30
	m.listMode = resultsSearch
	m.results = []models.Manga{{ID: "1", Title: "A"}, {ID: "2", Title: "B"}, {ID: "3", Title: "C"}}

	before := m.listTopRow()
	m.systemMsg = "Đã là bản mới nhất."
	after := m.listTopRow()
	if after == before {
		t.Fatal("a header line did not move the list; click mapping would be off by one")
	}

	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, Y: after + 2})
	if got := updated.(SearchModel).cursor; got != 2 {
		t.Errorf("click on third row selected %d, want 2", got)
	}
}

func TestSearchScreenFitsNarrowTerminals(t *testing.T) {
	for _, cols := range []int{60, 80} {
		for _, v := range []searchView{viewFeed, viewFavorites, viewHistory, viewSources, viewFilters} {
			m := testSearchModel()
			m.width, m.height = cols, 24
			m.view = v
			m.results = []models.Manga{{ID: "1", Title: "Blue Lock - Tiền Đạo Số 1", Provider: "TruyenQQ"}}
			view := m.View().Content
			lines := strings.Split(view, "\n")
			for _, line := range lines {
				if w := lipgloss.Width(line); w > cols {
					t.Fatalf("tab %d at %d cols: a %d-column line: %q", v, cols, w, line)
				}
			}
			if len(lines) > 24 {
				t.Errorf("tab %d at %dx24: %d rows", v, cols, len(lines))
			}
			if !strings.Contains(view, "Thoát") || !strings.Contains(view, "Bộ lọc]") {
				t.Errorf("tab %d at %d cols lost a hint or a tab", v, cols)
			}
		}
	}
}

func TestSearchScreenFitsOrSaysTooSmall(t *testing.T) {
	var results []models.Manga
	for i := 0; i < 40; i++ {
		results = append(results, models.Manga{ID: fmt.Sprint(i), Title: "Blue Lock - Tiền Đạo Số 1", Provider: "TruyenQQ"})
	}
	for _, cols := range []int{40, 54, 60, 80, 120} {
		for rows := 10; rows <= 30; rows++ {
			for _, v := range []searchView{viewFeed, viewFavorites, viewHistory, viewSources, viewFilters} {
				m := testSearchModel()
				m.width, m.height = cols, rows
				m.view = v
				m.results = results
				lines := strings.Split(m.View().Content, "\n")
				for _, line := range lines {
					if w := lipgloss.Width(line); w > cols {
						t.Fatalf("tab %d at %dx%d: a %d-column line", v, cols, rows, w)
					}
				}
				if len(lines) > rows {
					t.Fatalf("tab %d at %dx%d: %d rows", v, cols, rows, len(lines))
				}
			}
		}
	}

	// Common sizes get the real screen, not the notice.
	for _, size := range [][2]int{{60, 24}, {80, 24}, {80, 16}, {120, 30}} {
		for _, v := range []searchView{viewFeed, viewFavorites, viewHistory, viewSources, viewFilters} {
			m := testSearchModel()
			m.width, m.height = size[0], size[1]
			m.view = v
			m.results = results
			if strings.Contains(m.View().Content, "quá nhỏ") && !(v == viewFilters && size[1] < 20) {
				t.Errorf("tab %d at %dx%d shows the too-small notice", v, size[0], size[1])
			}
		}
	}
}

func TestClickOnTooSmallNoticeDoesNothing(t *testing.T) {
	m := testSearchModel()
	m.width, m.height = 30, 10
	m.listMode = resultsSearch
	m.results = []models.Manga{{ID: "a", Title: "A", Provider: "TruyenQQ"}}
	if !strings.Contains(m.View().Content, "quá nhỏ") {
		t.Fatal("setup: expected the too-small notice")
	}
	if _, cmd := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, Y: 0}); cmd != nil {
		if _, opened := cmd().(ViewMangaMsg); opened {
			t.Error("a click on the notice opened a manga")
		}
	}

	c := NewChapterListModel("m", "T", nil)
	c.setSize(80, 8)
	c.loading = false
	c.chapters = []models.Chapter{{ID: "c1", Number: "1"}}
	if !strings.Contains(c.View().Content, "quá nhỏ") {
		t.Fatal("chapter list at 80x8 should show the notice")
	}
	if _, cmd := c.Update(tea.MouseClickMsg{Button: tea.MouseLeft, Y: 0}); cmd != nil {
		if _, opened := cmd().(ViewChapterMsg); opened {
			t.Error("a click on the chapter-list notice opened a chapter")
		}
	}
}

func TestHeaderNoticeDoesNotPushScreenOffOrTriggerTooSmall(t *testing.T) {
	var results []models.Manga
	for i := 0; i < 40; i++ {
		results = append(results, models.Manga{ID: fmt.Sprint(i), Title: "Blue Lock", Provider: "TruyenQQ"})
	}
	for _, size := range [][2]int{{100, 30}, {80, 24}, {80, 20}, {60, 24}} {
		for _, notice := range []string{"system", "warning"} {
			m := testSearchModel()
			m.width, m.height = size[0], size[1]
			m.listMode = resultsSearch
			m.results = results
			if notice == "system" {
				m.systemMsg = "Đã là bản mới nhất."
			} else {
				m.providerErrors = map[string]string{"MangaDex": "connection refused"}
				m.providerCounts = map[string]int{"MangaDex": 0, "TruyenQQ": 40}
			}
			view := m.View().Content
			if strings.Contains(view, "quá nhỏ") {
				t.Errorf("%dx%d with a %s line shows the too-small notice", size[0], size[1], notice)
			}
			if h := len(strings.Split(view, "\n")); h > size[1] {
				t.Errorf("%dx%d with a %s line: %d rows", size[0], size[1], notice, h)
			}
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

func TestFailedSourcesAreListedInOrder(t *testing.T) {
	m := testSearchModel()
	m.results = []models.Manga{{ID: "1"}}
	m.providerErrors = map[string]string{"TruyenQQ": "x", "MangaDex": "x", "CuuTruyen": "x"}
	m.providerCounts = map[string]int{"TruyenQQ": 0, "MangaDex": 0, "CuuTruyen": 0, "BaoTangTruyen": 3}
	if got := m.headerNotice(); !strings.Contains(got, "CuuTruyen, MangaDex, TruyenQQ lỗi (1/4 nguồn)") {
		t.Errorf("notice = %q", got)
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

func TestSearchViewportScrollsWithCursor(t *testing.T) {
	m := testSearchModel()
	m.width = 80
	m.height = 12
	m.currentQuery = "shonen"
	for i := 0; i < 20; i++ {
		m.results = append(m.results, models.Manga{ID: fmt.Sprintf("m%d", i), Title: fmt.Sprintf("UniqueMangaTitle%d", i)})
	}

	visible := m.listVisibleItems()
	if visible < 1 {
		t.Fatalf("expected visible items > 0, got %d", visible)
	}

	target := visible + 3
	for i := 0; i < target; i++ {
		newM, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		m = newM.(SearchModel)
	}

	if m.cursor != target {
		t.Errorf("expected cursor %d, got %d", target, m.cursor)
	}
	if m.viewportStart <= 0 {
		t.Errorf("expected viewportStart > 0 after scrolling down, got %d", m.viewportStart)
	}

	view := m.View().Content
	if strings.Contains(view, m.results[0].Title) {
		t.Errorf("first result should be scrolled out of view")
	}

	for i := 0; i < target; i++ {
		newM, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		m = newM.(SearchModel)
	}

	if m.cursor != 0 {
		t.Errorf("expected cursor 0, got %d", m.cursor)
	}
	if m.viewportStart != 0 {
		t.Errorf("expected viewportStart 0 after scrolling back, got %d", m.viewportStart)
	}
}

func TestSearchWindowSizeAdjustsViewport(t *testing.T) {
	m := testSearchModel()
	m.width = 80
	m.height = 24
	m.results = make([]models.Manga, 100)
	m.cursor = 50
	m.viewportStart = 45

	newM, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	m = newM.(SearchModel)

	if m.height != 10 {
		t.Errorf("expected height 10, got %d", m.height)
	}
	visible := m.listVisibleItems()
	if m.cursor >= m.viewportStart+visible {
		t.Errorf("cursor %d should be inside viewport [%d, %d) after resize", m.cursor, m.viewportStart, m.viewportStart+visible)
	}
}

func TestSearchViewFitsTerminalHeight(t *testing.T) {
	m := testSearchModel()
	m.width = 80
	m.height = 12
	m.currentQuery = "shonen"
	for i := 0; i < 50; i++ {
		m.results = append(m.results, models.Manga{ID: fmt.Sprintf("m%d", i), Title: fmt.Sprintf("UniqueMangaTitle%d", i)})
	}

	view := m.View().Content
	plain := stripANSI(view)
	lines := strings.Count(plain, "\n")
	if lines > m.height {
		t.Errorf("rendered view has %d lines, exceeding terminal height %d", lines, m.height)
	}
}

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*[a-zA-Z]|\x1b_G[^\x1b]*\x1b\\\\")

func stripANSI(s string) string {
	return ansiRe.ReplaceAllString(s, "")
}
