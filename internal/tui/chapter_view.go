package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/KabosuNeko/Futon/internal/export"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
	"github.com/mattn/go-runewidth"
)

func (m ChapterListModel) View() tea.View {
	content, _ := m.buildContent()
	return tea.NewView(content)
}

// listTopRow is the 0-based terminal row of the first visible chapter.
func (m ChapterListModel) listTopRow() int {
	_, top := m.buildContent()
	return top
}

// buildContent renders the chapter list and returns the 0-based row of its
// first item, for mapping mouse clicks.
func (m ChapterListModel) buildContent() (string, int) {
	w, h := m.width, m.height
	if w == 0 || h == 0 {
		return "Loading...", 0
	}

	boxW := min(76, max(36, w-8))
	visible := m.visibleItems()
	boxH := visible + 4

	titleText := m.mangaTitle
	if titleText == "" {
		titleText = "Danh sách Chapter"
	}
	cleanedTitle := titleText
	if m.provider != nil {
		cleanedTitle = cleanTitle(titleText, m.provider.Name())
	}

	headerNode := titleStyle.Render("󰈙 " + cleanedTitle)
	if m.provider != nil {
		headerNode += "  " + providerBadge(m.provider.Name())
	}
	if m.inputBuffer != "" {
		jump := noticeStyle.Border(lipgloss.RoundedBorder()).BorderForeground(lipgloss.Color("3")).Padding(0, 1).
			Render(fmt.Sprintf("󰅂 Nhảy đến Chapter: %s█", m.inputBuffer))
		headerNode = lipgloss.JoinVertical(lipgloss.Center, headerNode, jump)
	}

	contentLines := []string{
		accentStyle.Render(fmt.Sprintf("󰋑 Danh sách chapter (%d)", len(m.chapters))),
		dimStyle.Render(strings.Repeat("─", max(1, boxW-4))),
	}

	if m.err != nil {
		contentLines = append(contentLines, errorStyle.Bold(true).Render(fmt.Sprintf("󰅚 Lỗi: %v", m.err)))
	} else if m.loading {
		contentLines = append(contentLines, loadingStyle.Render(" Đang tải danh sách chapter..."))
	} else if len(m.chapters) == 0 {
		contentLines = append(contentLines, dimStyle.Italic(true).Render("󰅚 Không có chapter nào."))
	} else {
		history, hasHistory := m.history, m.history != nil
		readBefore := -1
		if hasHistory {
			upTo := history.ReadUpTo()
			readBefore = slices.IndexFunc(m.chapters, func(ch models.Chapter) bool { return ch.ID == upTo })
		}

		viewportEnd := min(len(m.chapters), m.viewportStart+visible)
		maxLineW := boxW - 4
		for i := m.viewportStart; i < viewportEnd; i++ {
			ch := m.chapters[i]
			isCursor := i == m.cursor
			isHistory := hasHistory && ch.ID == history.ChapterID

			prefix := "  "
			if isCursor {
				prefix = "> "
			}

			title := ch.Title
			if title == "" {
				title = "Không tiêu đề"
			}

			truncW := maxLineW
			badge := ""
			if isHistory {
				badge = " [Đang đọc]"
				truncW = max(10, maxLineW-runewidth.StringWidth(badge))
			}
			label := title
			if ch.Number != "" {
				label = fmt.Sprintf("Ch. %s - %s", ch.Number, title)
			}
			if ch.Volume != "" {
				label = fmt.Sprintf("%s - %s", chapterLabel(ch), title)
			}
			isRead := i < readBefore || hasHistory && slices.Contains(history.ReadChapters, ch.ID)
			if isRead {
				label = "✓ " + label // the mark, not only the color, says it was read
			}
			line := runewidth.Truncate(prefix+label, truncW, "...")
			switch {
			case isCursor:
				line = accentStyle.Render(line)
			case isRead:
				line = dimStyle.Render(line)
			default:
				line = textStyle.Render(line)
			}
			if badge != "" {
				line += loadingStyle.Render(badge)
			}
			contentLines = append(contentLines, line)
		}
	}

	cardBox := cardStyle.Width(boxW).Height(boxH).Render(strings.Join(contentLines, "\n"))

	var footer string
	if m.inputBuffer != "" {
		footer = "[enter] Nhảy đến chapter  [esc] Hủy  [^c] Thoát"
	} else {
		footer = "[enter] Mở đọc  [↑/↓] Chọn  [ctrl+e] Xuất chap  [ctrl+a] Xuất cả bộ  [ctrl+f] Yêu thích  [gõ số] Nhảy chap  [esc] Quay lại"
	}

	// Wrap the hints to the card width: the block is centered on its widest
	// line, so a wider footer shifted the card off narrow terminals.
	footerNode := dimStyle.Width(boxW).Align(lipgloss.Center).Render(footer)
	content := lipgloss.JoinVertical(lipgloss.Center, headerNode, cardBox, footerNode)

	contentH := lipgloss.Height(content)
	topPad := max(0, (h-contentH)/2)
	// Card border, card header and divider sit above the first chapter.
	listTop := topPad + lipgloss.Height(headerNode) + 3

	placed := lipgloss.PlaceHorizontal(w, lipgloss.Center, content)
	if topPad > 0 {
		placed = strings.Repeat("\n", topPad) + placed
	}

	if m.flashMsg != "" {
		placed = placed + "\n" + noticeStyle.Render(runewidth.Truncate(m.flashMsg, w, "…"))
	}

	// Same rule as the search screen: a clipped list is worse than a notice.
	if lipgloss.Width(placed) > w || lipgloss.Height(placed) > h {
		return runewidth.Truncate(tooSmallNotice, w, "…"), 0
	}
	return placed, listTop
}

func (m *ChapterListModel) jumpToChapter(number string) bool {
	q := strings.TrimSpace(number)
	if q == "" {
		return false
	}
	lowerQ := strings.ToLower(q)
	for _, match := range []func(models.Chapter) bool{
		func(ch models.Chapter) bool { return ch.Number == q || export.ChapterNumber(ch.Title) == q },
		func(ch models.Chapter) bool { return strings.HasPrefix(ch.Number, q) },
		func(ch models.Chapter) bool { return strings.Contains(ch.Number, q) },
		func(ch models.Chapter) bool { return strings.Contains(strings.ToLower(ch.Title), lowerQ) },
	} {
		if i := slices.IndexFunc(m.chapters, match); i >= 0 {
			m.cursor = i
			m.adjustViewport()
			return true
		}
	}
	return false
}

// reloadHistory refreshes the cached reading position (after the chapter list
// loads and whenever the reader hands control back).
func (m *ChapterListModel) reloadHistory() {
	m.history = nil
	if m.mangaID == "" {
		return
	}
	providerName := ""
	if m.provider != nil {
		providerName = m.provider.Name()
	}
	if h, ok := storage.GetHistory(m.mangaID, providerName); ok {
		m.history = h
	}
}

func (m *ChapterListModel) restoreHistoryPosition() {
	if m.history == nil || len(m.chapters) == 0 {
		return
	}
	for i, ch := range m.chapters {
		if ch.ID == m.history.ChapterID {
			m.cursor = i
			m.adjustViewport()
			return
		}
	}
}

func (m ChapterListModel) visibleItems() int {
	visible := m.height - 10
	if m.inputBuffer != "" {
		visible -= 3
	}
	if visible < 4 {
		visible = 4
	}
	if visible > 18 {
		visible = 18
	}
	return visible
}

func (m *ChapterListModel) setSize(w, h int) {
	if w > 0 && h > 0 {
		m.width, m.height = w, h
	}
}

func (m *ChapterListModel) adjustViewport() {
	m.viewportStart = scrolledViewport(m.cursor, m.viewportStart, m.visibleItems(), len(m.chapters))
}

// moveCursor moves the cursor by delta, staying inside the list.
func (m *ChapterListModel) moveCursor(delta int) {
	m.cursor = max(0, min(len(m.chapters)-1, m.cursor+delta))
	m.adjustViewport()
}
