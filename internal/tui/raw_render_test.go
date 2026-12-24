package tui

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
	"github.com/charmbracelet/x/ansi"
)

// collectRawPayloads executes cmd and concatenates every tea.RawMsg payload it
// produces, walking tea.BatchMsg children.
func collectRawPayloads(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	var b strings.Builder
	var walk func(tea.Cmd)
	walk = func(c tea.Cmd) {
		if c == nil {
			return
		}
		switch msg := c().(type) {
		case tea.RawMsg:
			b.WriteString(fmt.Sprint(msg.Msg))
		case tea.BatchMsg:
			for _, sub := range msg {
				walk(sub)
			}
		}
	}
	walk(cmd)
	return b.String()
}

func TestReaderViewIsBlankNonEmpty(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.step = stepRead
	m.width = 80
	m.height = 24

	view := m.View().Content
	if view == "" {
		t.Fatal("blank view must stay non-empty: an empty view makes the v2 renderer erase the screen every frame")
	}
	if strings.TrimSpace(view) != "" {
		t.Errorf("expected the renderer view to contain only spaces, got %q", view)
	}
	if strings.Contains(view, "\x1b") {
		t.Errorf("expected no escape sequences in the renderer view, got %q", view)
	}
}

func TestReaderFrameEmittedOnlyWhenChanged(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.step = stepFetchURLs
	m.width = 80
	m.height = 24

	first, cmd := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if frame := collectRawPayloads(cmd); !strings.Contains(frame, "Đang lấy danh sách ảnh...") {
		t.Fatalf("expected first raw frame, got %q", frame)
	}

	// Same frame content: must not re-emit (a redundant raw would clear and
	// redraw the pending image).
	_, cmd2 := first.(ReaderModel).Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if cmd2 != nil {
		t.Errorf("expected no cmd for an unchanged frame, got %v", cmd2)
	}
}

func TestReaderFirstFrameMsgForcesRepaint(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.step = stepFetchURLs
	m.width = 80
	m.height = 24

	_, cmd := m.Update(readerFirstFrameMsg{})
	payload := collectRawPayloads(cmd)
	if !strings.Contains(payload, "Đang lấy danh sách ảnh...") {
		t.Fatalf("expected forced first-frame repaint, got %q", payload)
	}
	// The wrapper must not append a duplicate frame.
	if n := strings.Count(payload, "\x1b[H\x1b[2J"); n != 1 {
		t.Errorf("expected exactly one frame, got %d:\n%q", n, payload)
	}
}

func TestReaderPageReadyFrameContainsImage(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.step = stepRead
	m.total = 3
	m.currentIdx = 1
	m.width = 80
	m.height = 24
	m.imageData = [][]byte{{1}, {1}, {1}}

	rendered := imgrender.RenderedImage{
		EscapeSequence: "\x1b_Gf=100,a=T;PAYLOAD\x1b\\",
		WidthPx:        800,
		HeightPx:       1200,
	}
	m.setCached(m.currentIdx, rendered)

	_, cmd := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
	frame := collectRawPayloads(cmd)
	if !strings.Contains(frame, rendered.EscapeSequence) {
		t.Errorf("expected the page-ready frame to contain the image escape, got %q", frame)
	}
	if !strings.Contains(frame, "Trang 2/3") {
		t.Errorf("expected page footer in the page-ready frame, got %q", frame)
	}

	ox, oy, _, _ := m.imageRect(rendered)
	wantMove := fmt.Sprintf("\x1b[%d;%dH", oy+1, ox+1)
	if !strings.Contains(frame, wantMove) {
		t.Errorf("expected image cursor position %q in frame %q", wantMove, frame)
	}
}

func TestReaderResizeReframes(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.step = stepRead
	m.total = 1
	m.imageData = [][]byte{{1}}
	m.width = 80
	m.height = 24

	rendered := imgrender.RenderedImage{EscapeSequence: "\x1b_Gimg\x1b\\", WidthPx: 10, HeightPx: 10}

	newM, cmd := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if frame := collectRawPayloads(cmd); frame != "" {
		t.Errorf("the old page must stay up while the new size renders, got %q", frame)
	}

	sm := newM.(ReaderModel)
	_, cmd2 := sm.Update(renderDoneMsg{index: 0, chapterID: "c1", gen: sm.renderGen, img: rendered})
	frame := collectRawPayloads(cmd2)
	if !strings.Contains(frame, rendered.EscapeSequence) {
		t.Errorf("expected re-rendered image frame after resize, got %q", frame)
	}
	if !strings.Contains(frame, "Trang 1/1") {
		t.Errorf("expected footer after resize, got %q", frame)
	}
}

// Changing page must go from one image to the next in a single synchronized
// paint, with nothing drawn while a downloaded page renders.
func TestReaderPageChangeDoesNotFlicker(t *testing.T) {
	for _, fitWidth := range []bool{false, true} {
		m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
		m.step = stepRead
		m.fitWidth = fitWidth
		m.total = 3
		m.imageData = [][]byte{{1}, {1}, nil}
		m.setCached(0, imgrender.RenderedImage{EscapeSequence: "IMG0", WidthPx: 10, HeightPx: 10})
		m.lastFrame = m.frameContent()

		next, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		m = next.(ReaderModel)
		if m.currentIdx != 1 || !m.isLoading {
			t.Fatalf("fitWidth=%v: page %d, loading %v", fitWidth, m.currentIdx, m.isLoading)
		}
		if frame := m.frameContent(); frame != "" {
			t.Errorf("fitWidth=%v: painted while rendering: %q", fitWidth, frame)
		}

		next, cmd := m.Update(renderDoneMsg{
			index: 1, chapterID: "c1", gen: m.renderGen, windowed: fitWidth, totalRows: 1,
			img: imgrender.RenderedImage{EscapeSequence: "IMG1", WidthPx: 10, HeightPx: 10},
		})
		payload := collectRawPayloads(cmd)
		if !strings.HasPrefix(payload, "\x1b[?2026h") || !strings.HasSuffix(payload, "\x1b[?2026l") || strings.Count(payload, "IMG1") != 1 {
			t.Errorf("fitWidth=%v: want one synchronized paint of the new page, got %q", fitWidth, payload)
		}

		// A page that is not downloaded yet says so.
		next, _ = next.(ReaderModel).Update(tea.KeyPressMsg{Code: tea.KeyRight})
		if frame := next.(ReaderModel).frameContent(); !strings.Contains(frame, "Đang tải trang 3...") {
			t.Errorf("fitWidth=%v: no loading text for a missing page: %q", fitWidth, frame)
		}
	}
}

// A Sixel page is drawn over the one before without a screen clear: rows
// outside it are erased, and on its rows only the cells where the old page
// shows beyond it, never a cell of a page the new one covers (Konsole would
// drop it).
func TestReaderSixelPagesOverpaint(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.step = stepRead
	m.width, m.height = 80, 24
	m.total = 2
	m.imageData = [][]byte{{1}, {1}}
	// 8x16 cells: page 1 is 84x80 px at cell (34,8) and paints 84 rows of
	// pixels (whole 6px Sixel bands), page 2 is 600x300 px at cell (2,1).
	m.setCached(0, imgrender.RenderedImage{EscapeSequence: "\x1bPIMG0\x1b\\", WidthPx: 84, HeightPx: 80})
	m.setCached(1, imgrender.RenderedImage{EscapeSequence: "\x1bPIMG1\x1b\\", WidthPx: 600, HeightPx: 300})

	paint := func(idx int) string {
		m.currentIdx = idx
		next, cmd := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
		m = next.(ReaderModel)
		return collectRawPayloads(cmd)
	}
	if payload := paint(0); !strings.Contains(payload, clearScreenSeq) {
		t.Errorf("the first page must clear the screen: %q", payload)
	}
	payload := paint(1)
	if strings.Contains(payload, "\x1b[2J") || !strings.Contains(payload, "IMG1") {
		t.Fatalf("want the covering page without a screen clear: %q", payload)
	}
	for _, want := range []string{"\x1b[1;1H\x1b[2K", "\x1b[21;1H\x1b[2K", "\x1b[24;1H\x1b[2K"} {
		if !strings.Contains(payload, want) {
			t.Errorf("missing erase %q in %q", want, payload)
		}
	}
	if strings.Contains(payload, "\x1b[2;1H\x1b[2K") || regexp.MustCompile(`\x1b\[\d+X`).MatchString(payload) {
		t.Error("no row of the image may be erased (Konsole drops the whole image)")
	}
	if strings.Index(payload, "Trang 2/2") < strings.Index(payload, "\x1b[24;1H\x1b[2K") {
		t.Error("the footer must be drawn after the erase")
	}
	payload = paint(0)
	if strings.Contains(payload, "\x1b[2J") {
		t.Errorf("a smaller page must not clear the screen: %q", payload)
	}
	// The old page shows right of the new one from its partly covered cell 45.
	for _, want := range []string{"\x1b[8;1H\x1b[2K", "\x1b[9;3H\x1b[32X", "\x1b[13;45H\x1b[33X", "\x1b[14;1H\x1b[2K", "\x1b[15;1H\x1b[2K"} {
		if i := strings.Index(payload, want); i < 0 || i > strings.Index(payload, "IMG0") {
			t.Errorf("erase %q missing or after the image in %q", want, payload)
		}
	}
	if strings.Contains(payload, "\x1b[9;1H\x1b[2K") {
		t.Error("a row of the new page must not be erased whole")
	}
}

// A resize wipes the screen, so the page is painted again even when its frame
// comes out equal to the last one.
func TestReaderResizeRepaintsEqualFrame(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	m.step = stepRead
	m.total = 1
	m.imageData = [][]byte{{1}}
	img := imgrender.RenderedImage{EscapeSequence: "IMG0", WidthPx: 10, HeightPx: 10}
	m.setCached(0, img)
	m.lastFrame = m.frameContent()

	next, _ := m.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
	m = next.(ReaderModel)
	_, cmd := m.Update(renderDoneMsg{index: 0, chapterID: "c1", gen: m.renderGen, img: img})
	if payload := collectRawPayloads(cmd); !strings.Contains(payload, "IMG0") {
		t.Errorf("page not repainted after a resize: %q", payload)
	}
}

func TestClearScreenCmdEmitsRaw(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", nil, 0, -1, nil)
	deleteSeq := m.renderer.Clear()
	payload := collectRawPayloads(m.clearScreenCmd())
	if !strings.Contains(payload, deleteSeq) {
		t.Errorf("clearScreenCmd payload missing image delete, got %q", payload)
	}
	if !strings.Contains(payload, "\x1b[H\x1b[2J") {
		t.Errorf("clearScreenCmd payload missing clear+home, got %q", payload)
	}
	if strings.Index(payload, deleteSeq) > strings.Index(payload, "\x1b[H\x1b[2J") {
		t.Errorf("image delete must precede the clear, got %q", payload)
	}
}

func TestReaderEscLeavesWithCmd(t *testing.T) {
	m := NewReaderModel("m1", "Title", "c1", "1", []string{"c1"}, 0, -1, nil)
	m.step = stepRead
	m.width = 80
	m.height = 24

	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("expected esc to return the save/clear/back command sequence")
	}
}

func splitSearchModelWithCover() (SearchModel, imgrender.RenderedImage) {
	m := testSearchModel()
	m.width = 100
	m.height = 24
	m.results = []models.Manga{
		{ID: "m1", Title: "One Piece", CoverURL: "https://example.com/cover.jpg", Provider: "MangaDex"},
	}
	m.cursor = 0
	rendered := imgrender.RenderedImage{
		EscapeSequence: "\x1b_Gf=100,a=T;COVER\x1b\\",
		WidthPx:        100,
		HeightPx:       150,
	}
	return m, rendered
}

func TestSearchViewHasNoCoverEscapes(t *testing.T) {
	m, rendered := splitSearchModelWithCover()
	m.currentCover = &rendered

	view := m.View().Content
	for _, seq := range []string{"\x1b_G", "\x1b[s", "\x1b[u", rendered.EscapeSequence} {
		if strings.Contains(view, seq) {
			t.Errorf("cover sequence %q must not be part of the rendered view", seq)
		}
	}
}

// nextCoverPaint waits out the deferred cover paint scheduled by Update and
// returns the raw payload it produces.
func nextCoverPaint(t *testing.T, m SearchModel, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		t.Fatal("expected a deferred cover paint command")
	}
	for _, msg := range collectMessages(cmd) {
		if paint, ok := msg.(coverPaintMsg); ok {
			_, rawCmd := m.Update(paint)
			return collectRawPayloads(rawCmd)
		}
	}
	t.Fatal("expected a coverPaintMsg")
	return ""
}

func TestSearchCoverDrawEmitsRawSequence(t *testing.T) {
	m, rendered := splitSearchModelWithCover()

	newM, cmd := m.Update(coverRenderedMsg{
		mangaID:  "m1",
		coverURL: "https://example.com/cover.jpg",
		box:      m.previewBox(),
		rendered: rendered,
	})
	sm := newM.(SearchModel)
	if sm.currentCover == nil {
		t.Fatal("expected currentCover to be set")
	}

	payload := nextCoverPaint(t, sm, cmd)
	if payload == "" {
		t.Fatal("expected a raw cover paint")
	}
	for _, want := range []string{
		"\x1b_Ga=d,d=A,q=2\x1b\\",
		"\x1b_Ga=d,d=a,q=2\x1b\\",
		"\x1b[s",
		"\x1b[u",
		rendered.EscapeSequence,
	} {
		if !strings.Contains(payload, want) {
			t.Errorf("cover paint missing %q, got %q", want, payload)
		}
	}

	key := sm.coverPaintState()
	wantMove := fmt.Sprintf("\x1b[%d;%dH", key.imgRow, key.imgCol)
	if !strings.Contains(payload, wantMove) {
		t.Errorf("cover paint missing image position %q, got %q", wantMove, payload)
	}
}

func TestSearchCoverClearOnHide(t *testing.T) {
	m, rendered := splitSearchModelWithCover()

	newM, paintCmd := m.Update(coverRenderedMsg{
		mangaID:  "m1",
		coverURL: "https://example.com/cover.jpg",
		box:      m.previewBox(),
		rendered: rendered,
	})
	sm := newM.(SearchModel)
	if sm.currentCover == nil {
		t.Fatal("expected currentCover to be set")
	}
	_ = nextCoverPaint(t, sm, paintCmd)

	// A failed search clears the cover.
	newM2, cmd := sm.Update(resultsMsg{Err: errors.New("boom")})
	sm2 := newM2.(SearchModel)
	if sm2.currentCover != nil {
		t.Fatal("expected currentCover to be cleared on search error")
	}

	payload := nextCoverPaint(t, sm2, cmd)
	if !strings.Contains(payload, "\x1b_Ga=d,d=A,q=2\x1b\\") || !strings.Contains(payload, "\x1b_Ga=d,d=a,q=2\x1b\\") {
		t.Errorf("expected image delete sequences after hiding the cover, got %q", payload)
	}
	if strings.Contains(payload, rendered.EscapeSequence) {
		t.Errorf("cleared cover must not be redrawn, got %q", payload)
	}
}

// The erase before a cover also covers the line that stands in for it.
func TestSearchCoverPaintKeepsTheStatusLine(t *testing.T) {
	m, _ := splitSearchModelWithCover()
	for text, set := range map[string]func(*SearchModel){
		"Đang tải ảnh bìa": func(m *SearchModel) { m.coverLoading = true },
		"Chưa tải ảnh bìa": func(*SearchModel) {},
		"Không có ảnh bìa": func(m *SearchModel) { m.results[0].CoverURL = "" },
	} {
		m := m
		m.results = slices.Clone(m.results)
		set(&m)
		row, col := 0, 0
		for i, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
			if before, _, ok := strings.Cut(line, text); ok {
				row, col = i+1, ansi.StringWidth(before[:strings.LastIndex(before, "│")])+3
			}
		}
		if row == 0 {
			t.Fatalf("%q is not on screen", text)
		}
		paint := m.coverSequence(m.coverPaintState())
		_, after, ok := strings.Cut(paint, fmt.Sprintf("\x1b[%d;%dH", row, col))
		if !ok || !strings.Contains(ansi.Strip(after), text) {
			t.Errorf("%q at %d;%d is erased by %q", text, row, col, paint)
		}
	}
}

// On an 80 column terminal the year and status need two rows.
func TestSearchCoverAreaHoldsNoDetails(t *testing.T) {
	m, rendered := splitSearchModelWithCover()
	m.width, m.currentCover = 80, &rendered
	m.results[0].Year, m.results[0].Status, m.results[0].Genres = "2024", "completed", []string{"Action"}
	key := m.coverPaintState()
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	if !strings.Contains(strings.Join(lines, "\n"), "[Action]") {
		t.Fatal("the genre is not on screen")
	}
	for row := key.clearFrom; row <= key.clearTo; row++ {
		if under := ansi.Cut(lines[row-1], key.eraseCol-1, key.eraseCol-1+key.eraseW); strings.TrimSpace(under) != "" {
			t.Errorf("row %d: the cover erases %q", row, under)
		}
	}
}

func TestSearchCoverClearsWhenLayoutLeavesSplit(t *testing.T) {
	m, rendered := splitSearchModelWithCover()

	newM, paintCmd := m.Update(coverRenderedMsg{
		mangaID:  "m1",
		coverURL: "https://example.com/cover.jpg",
		box:      m.previewBox(),
		rendered: rendered,
	})
	sm := newM.(SearchModel)
	_ = nextCoverPaint(t, sm, paintCmd)

	newM2, cmd := sm.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	sm2 := newM2.(SearchModel)
	// Sixel pixels stay in the old preview cells, so the renderer clears and
	// redraws; a raw erase could land on the view already drawn after it.
	// (A tick command runs only once.)
	var raw, into string
	cleared := false
	for _, msg := range collectMessages(cmd) {
		switch msg := msg.(type) {
		case tea.RawMsg:
			raw += fmt.Sprint(msg.Msg)
		case coverPaintMsg:
			_, rawCmd := sm2.Update(msg)
			into = collectRawPayloads(rawCmd)
		default:
			cleared = cleared || msg == tea.ClearScreen()
		}
	}
	if !cleared || raw != "" {
		t.Errorf("leaving the split layout: renderer clear = %v, raw output = %q", cleared, raw)
	}
	want := "\x1b_Ga=d,d=A,q=2\x1b\\\x1b_Ga=d,d=a,q=2\x1b\\"
	if into != want {
		t.Errorf("leaving the split layout payload = %q, want %q", into, want)
	}
	if key := sm2.coverPaintState(); key.isSplit {
		t.Error("expected narrow layout to disable the split preview")
	}
}

func TestSearchCoverPaintNotRepeatedOnUnrelatedMsg(t *testing.T) {
	m, rendered := splitSearchModelWithCover()

	newM, paintCmd := m.Update(coverRenderedMsg{
		mangaID:  "m1",
		coverURL: "https://example.com/cover.jpg",
		box:      m.previewBox(),
		rendered: rendered,
	})
	sm := newM.(SearchModel)
	if payload := nextCoverPaint(t, sm, paintCmd); payload == "" {
		t.Fatal("expected the initial cover paint")
	}

	_, cmd := sm.Update(clearFlashMsg{})
	if payload := collectRawPayloads(cmd); payload != "" {
		t.Errorf("unrelated message must not repaint the cover, got %q", payload)
	}
}

func TestSearchRepaintCoverAfterReaderExit(t *testing.T) {
	m, rendered := splitSearchModelWithCover()
	m.currentCover = &rendered
	m.coverKey = m.coverPaintState()

	cmd := m.repaintCoverCmd()
	if cmd == nil {
		t.Fatal("expected a repaint command")
	}
	msg := cmd()
	if _, ok := msg.(coverPaintMsg); !ok {
		t.Fatalf("expected coverPaintMsg, got %T", msg)
	}
	_, rawCmd := m.Update(msg)
	payload := collectRawPayloads(rawCmd)
	if !strings.Contains(payload, rendered.EscapeSequence) {
		t.Errorf("repaint must redraw the cover, got %q", payload)
	}
	if !strings.Contains(payload, "\x1b_Ga=d,d=A,q=2\x1b\\") {
		t.Errorf("repaint must clear the old image first, got %q", payload)
	}
}

func TestBackToSearchRepaintsCover(t *testing.T) {
	m, rendered := splitSearchModelWithCover()
	m.currentCover = &rendered
	m.coverKey = m.coverPaintState()

	app := NewAppModel("dev")
	app.state = stateChapters
	app.search = m

	updated, cmd := app.Update(BackToSearchMsg{})
	if cmd == nil {
		t.Fatal("expected the search state to schedule a cover repaint")
	}
	app = updated.(AppModel)
	_, rawCmd := app.Update(cmd())
	if payload := collectRawPayloads(rawCmd); !strings.Contains(payload, rendered.EscapeSequence) {
		t.Errorf("expected the cover repaint after returning to search, got %q", payload)
	}
}

func TestClearCoverCmdRemovesImageWithoutRedraw(t *testing.T) {
	m, rendered := splitSearchModelWithCover()
	m.currentCover = &rendered
	m.coverKey = m.coverPaintState()

	payload := collectRawPayloads(m.clearCoverCmd())
	if payload == "" {
		t.Fatal("expected a raw cover clear")
	}
	for _, want := range []string{"\x1b_Ga=d,d=A,q=2\x1b\\", "\x1b_Ga=d,d=a,q=2\x1b\\", "\x1b[s", "\x1b[u"} {
		if !strings.Contains(payload, want) {
			t.Errorf("cover clear missing %q, got %q", want, payload)
		}
	}
	if strings.Contains(payload, rendered.EscapeSequence) {
		t.Errorf("cover clear must not redraw the image, got %q", payload)
	}
	if m.coverKey != (coverPaintKey{}) {
		t.Errorf("cover clear must invalidate pending paints, got %+v", m.coverKey)
	}
}

func TestLeaveSearchClearsCoverBeforeChapters(t *testing.T) {
	app := NewAppModel("dev")
	app.search.width = 100
	app.search.height = 24
	app.search.results = []models.Manga{
		{ID: "m1", Title: "One Piece", CoverURL: "https://example.com/cover.jpg", Provider: "MangaDex"},
	}
	rendered := imgrender.RenderedImage{
		EscapeSequence: "\x1b_Gf=100,a=T;COVER\x1b\\",
		WidthPx:        100,
		HeightPx:       150,
	}
	app.search.currentCover = &rendered
	app.search.coverKey = app.search.coverPaintState()

	updated, cmd := app.Update(ViewMangaMsg{MangaID: "m1", Title: "One Piece", ProviderName: "MangaDex"})
	if cmd == nil {
		t.Fatal("expected a clear command before switching to chapters")
	}
	if updated.(AppModel).state == stateChapters {
		t.Error("state must not switch before the cover clear has been emitted")
	}

	updated2, _ := updated.(AppModel).Update(chaptersReadyMsg{})
	if updated2.(AppModel).state != stateChapters {
		t.Error("chaptersReadyMsg must switch to the chapter list")
	}
}
