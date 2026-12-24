package tui

import (
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
)

func TestChapterListFitsAnEightyColumnTerminal(t *testing.T) {
	m := NewChapterListModel("m", "Blue Lock", nil)
	m.setSize(80, 24)
	m.loading = false
	for i := 1; i <= 40; i++ {
		m.chapters = append(m.chapters, models.Chapter{ID: string(rune('a' + i)), Number: "1", Title: "Ước mơ"})
	}

	lines := strings.Split(m.View().Content, "\n")
	for _, line := range lines {
		if w := lipgloss.Width(line); w > 80 {
			t.Fatalf("a %d-column line on an 80-column terminal: %q", w, line)
		}
	}
	if len(lines) > 24 {
		t.Errorf("view is %d rows on a 24-row terminal", len(lines))
	}
	if !strings.Contains(m.View().Content, "Quay lại") {
		t.Error("the esc hint was lost")
	}
}

func TestChapterListFitsOrSaysTooSmall(t *testing.T) {
	for rows := 6; rows <= 24; rows++ {
		m := NewChapterListModel("m", "Blue Lock", nil)
		m.setSize(80, rows)
		m.loading = false
		for i := 0; i < 40; i++ {
			m.chapters = append(m.chapters, models.Chapter{ID: string(rune('a' + i)), Number: "1"})
		}
		if h := len(strings.Split(m.View().Content, "\n")); h > rows {
			t.Errorf("chapter list at 80x%d: %d rows", rows, h)
		}
		if rows >= 12 && strings.Contains(m.View().Content, "quá nhỏ") {
			t.Errorf("chapter list at 80x%d shows the notice but fits", rows)
		}
	}
}

func TestChaptersBeforeTheLastReadOneAreMarkedRead(t *testing.T) {
	m := NewChapterListModel("m", "Blue Lock", nil)
	m.setSize(100, 30)
	m.loading = false
	for _, n := range []string{"1", "2", "3", "4"} {
		m.chapters = append(m.chapters, models.Chapter{ID: "c" + n, Number: n, Title: "T" + n})
	}
	m.history = &storage.ReadHistory{ChapterID: "c3"}
	m.cursor = 3

	view := m.View().Content
	for _, want := range []string{"✓ Ch. 1 - T1", "✓ Ch. 2 - T2", "Ch. 3 - T3", "[Đang đọc]", "Ch. 4 - T4"} {
		if !strings.Contains(view, want) {
			t.Errorf("missing %q in:\n%s", want, view)
		}
	}
	for _, notRead := range []string{"✓ Ch. 3", "✓ Ch. 4"} {
		if strings.Contains(view, notRead) {
			t.Errorf("%q is marked read; only chapters before the last-read one are", notRead)
		}
	}

	m.history = nil
	if strings.Contains(m.View().Content, "✓") {
		t.Error("without history no chapter is read")
	}
}

func TestJumpPrefersTheExactChapterNumber(t *testing.T) {
	m := NewChapterListModel("A", "T", nil)
	m.chapters = []models.Chapter{{Title: "Chương 1.5"}, {Title: "Chap 05"}, {Title: "Chương 15"}}
	if !m.jumpToChapter("5") || m.cursor != 1 {
		t.Errorf("5 jumped to %q", m.chapters[m.cursor].Title)
	}
}
