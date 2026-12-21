package tui

import (
	"fmt"
	"image/color"
	"maps"
	"path"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/KabosuNeko/Futon/internal/storage"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
	"github.com/mattn/go-runewidth"
)

func (m SearchModel) View() tea.View {
	content, _ := m.buildContent()
	return tea.NewView(content)
}

const tooSmallNotice = "Cửa sổ quá nhỏ, hãy phóng to terminal"

// buildContent renders the search screen and computes its geometry. Cover
// escape sequences are not part of the returned content; they are painted
// out-of-band with tea.Raw because the v2 cell renderer strips them.
func (m SearchModel) buildContent() (string, searchLayout) {
	if m.width == 0 || m.height == 0 {
		return "Loading...", searchLayout{}
	}

	boxStyle := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(boxColor(m.input.Value())).
		Padding(0, 1)

	header := boxStyle.Render(m.input.View())

	tabBar := m.renderTabBar()

	headerParts := []string{header, tabBar}
	if line := m.headerNotice(); line != "" {
		headerParts = append(headerParts, line)
	}

	headerNode := lipgloss.JoinVertical(lipgloss.Center, headerParts...)

	statusStyle := warnStyle.MarginTop(1)

	var listContent string

	if m.view == viewFilters {
		listContent = m.renderFilterModal()
	} else if m.view == viewSources {
		// Always reachable: a feed error is often fixed by changing sources.
		listContent = m.renderSources()
	} else if m.err != nil {
		errStyle := errorStyle.MarginTop(1).Width(min(m.width-4, 100))
		listContent = errStyle.Render(fmt.Sprintf("󰅚 Lỗi: %v", m.err))
	} else if m.view == viewFeed && m.isSearching && len(m.results) == 0 {
		msg := " Đang tìm kiếm..."
		if m.listMode != resultsSearch {
			msg = "󰑓 Đang nạp danh sách truyện mới..."
		} else if len(m.searchingProviders) > 0 {
			msg = fmt.Sprintf(" Đang tìm trên %s...", strings.Join(m.searchingProviders, ", "))
		}
		listContent = statusStyle.Render(msg)
	} else if m.loadingFavorites {
		listContent = statusStyle.Render(" Đang tải danh sách yêu thích...")
	} else if m.loadingHistory {
		listContent = statusStyle.Render(" Đang tải lịch sử đọc...")
	} else if m.view == viewFavorites {
		listContent = m.renderFavorites()
	} else if m.view == viewHistory {
		listContent = m.renderHistory()
	} else if len(m.currentQuery) >= 3 && len(m.results) == 0 {
		listContent = dimStyle.MarginTop(1).Render("Không tìm thấy kết quả.")
	} else if len(m.results) > 0 {
		listContent = m.renderSearchResults()
	}

	hasItems := (m.view == viewFeed && len(m.results) > 0) ||
		(m.view == viewFavorites && len(m.filteredFavIndices()) > 0) ||
		(m.view == viewHistory && len(m.filteredHistoryIndices()) > 0)

	var listPaneW, previewPaneW int
	isSplit := m.listIsCard() && hasItems

	var body string
	if isSplit {
		preview := m.renderPreviewPane()
		previewPaneW = m.previewPaneWidth()
		listPaneW = m.listPaneWidth()
		body = lipgloss.JoinHorizontal(lipgloss.Top, listContent, "   ", preview)
	} else {
		body = listContent
	}

	footer := m.renderFooter()

	var content string
	if body != "" {
		content = lipgloss.JoinVertical(lipgloss.Center, headerNode, "", body, "", footer)
	} else {
		content = lipgloss.JoinVertical(lipgloss.Center, headerNode, "", footer)
	}

	contentH := lipgloss.Height(content)
	contentW := lipgloss.Width(content)
	topPad := max(0, (m.height-contentH)/2)
	topRow := topPad + 1
	leftCol := max(1, (m.width-contentW)/2+1)

	placed := lipgloss.PlaceHorizontal(m.width, lipgloss.Center, content)
	if topPad > 0 {
		placed = strings.Repeat("\n", topPad) + placed
	}

	if m.flashMsg != "" {
		flashStyle := lipgloss.NewStyle().
			Foreground(lipgloss.Color("226")).
			Bold(true)
		placed = placed + "\n" + flashStyle.Render(runewidth.Truncate(m.flashMsg, m.width, "…"))
	}

	// The input box and the filter modal have fixed sizes, and wrapped tabs
	// or hints take extra rows: on a terminal too small for the result, say
	// so instead of drawing a clipped screen.
	if lipgloss.Width(placed) > m.width || lipgloss.Height(placed) > m.height {
		return runewidth.Truncate(tooSmallNotice, m.width, "…"), searchLayout{}
	}

	headerH := lipgloss.Height(headerNode)
	// 1-based row where the body starts (header, then a blank line).
	bodyRow := topRow + headerH + 1
	layout := searchLayout{listTop: bodyRow - 1 + m.listItemOffset()}

	key := coverPaintKey{gen: m.coverGen}
	if isSplit {
		actualListW := listPaneW + 3
		previewCol := leftCol + actualListW

		imgRow := bodyRow + previewImageRowOffset
		boxH := m.listVisibleItems() + 4
		previewInnerW := previewPaneW - 4

		key.isSplit = true
		key.clearFrom = bodyRow + 8
		key.clearTo = bodyRow + boxH - 2
		key.eraseCol = previewCol + 3
		key.eraseW = max(1, previewInnerW-2)

		if m.currentCover != nil && m.currentCover.EscapeSequence != "" {
			cellW, _ := imgrender.CellSize()
			imgCellW := max(1, m.currentCover.WidthPx/cellW)
			indent := max(1, (previewInnerW-imgCellW)/2)
			key.draw = true
			key.imgRow = imgRow
			key.imgCol = previewCol + 2 + indent
		}
	}

	layout.cover = key
	return placed, layout
}

func (m SearchModel) renderPreviewPane() string {
	focused, ok := m.focusedManga()
	if !ok {
		return ""
	}

	w := m.previewPaneWidth()
	contentLines := []string{
		accentStyle.Render("󰋼 Chi tiết manga"),
		dimStyle.Render(strings.Repeat("─", max(1, w-4))),
	}

	cleanedTitle := cleanTitle(focused.Title, focused.Provider)
	if cleanedTitle == "" {
		cleanedTitle = focused.ID
	}
	contentLines = append(contentLines, textStyle.Bold(true).Render(runewidth.Truncate(cleanedTitle, w-4, "...")))

	// Every field keeps its row when empty: the cover is painted at a fixed row.
	var source, author string
	if focused.Provider != "" {
		source = dimStyle.Render("Nguồn: ") + providerBadge(focused.Provider)
	}
	if focused.Author != "" {
		author = dimStyle.Render("Tác giả: ") + textStyle.Render(runewidth.Truncate(focused.Author, w-14, "..."))
	}

	var metaParts []string
	if focused.Year != "" {
		metaParts = append(metaParts, dimStyle.Render("Năm: ")+textStyle.Render(focused.Year))
	}
	if focused.Status != "" {
		st := focused.Status
		switch st {
		case "ongoing":
			st = "Đang ra"
		case "completed":
			st = "Hoàn thành"
		case "hiatus":
			st = "Tạm ngưng"
		case "cancelled":
			st = "Đã hủy"
		}
		metaParts = append(metaParts, dimStyle.Render("Trạng thái: ")+textStyle.Render(st))
	}

	var genreBadges []string
	currLen := 0
	for _, g := range focused.Genres {
		badge := "[" + g + "]"
		badgeW := runewidth.StringWidth(badge) + 1
		if currLen+badgeW > w-6 && len(genreBadges) > 0 {
			break
		}
		genreBadges = append(genreBadges, accentStyle.Bold(false).Render(badge))
		currLen += badgeW
	}

	contentLines = append(contentLines, source, author,
		strings.Join(metaParts, "  ·  "), strings.Join(genreBadges, " "), "", "")

	boxH := m.listVisibleItems() + 4
	if m.coverLoading {
		contentLines = append(contentLines, loadingStyle.Render("⏳ Đang tải ảnh bìa..."))
	} else if m.currentCover != nil {
		_, cellH := imgrender.CellSize()
		imgRows := min(max(1, m.currentCover.HeightPx/cellH), max(2, boxH-11))
		contentLines = append(contentLines, make([]string, imgRows)...)
	} else if focused.CoverURL == "" {
		contentLines = append(contentLines, dimStyle.Render("󰋩 (Không có ảnh bìa)"))
	} else {
		contentLines = append(contentLines, dimStyle.Render("󰋩 (Chưa tải ảnh bìa)"))
	}

	return cardStyle.Width(w).Height(boxH).Render(strings.Join(contentLines, "\n"))
}

var providerColors = map[string]string{
	"MangaDex":      "3",
	"CuuTruyen":     "2",
	"TruyenQQ":      "6",
	"BaoTangTruyen": "4",
}

func providerBadge(provider string) string {
	color, ok := providerColors[provider]
	if !ok {
		color = "7"
	}
	return lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color(color)).Render("[" + provider + "]")
}

// renderList draws a list: a bordered card on wide screens, else a bare title
// and rows.
func (m SearchModel) renderList(title, emptyMsg string, items []string, cursor int) string {
	w := m.listPaneWidth()
	visible := m.listVisibleItems()
	isCard := m.listIsCard()
	frame := func(content string) string {
		if !isCard {
			return content
		}
		return cardStyle.Width(w).Height(visible + 4).Render(content)
	}

	if len(items) == 0 && emptyMsg != "" {
		return frame(dimStyle.MarginTop(1).Render(emptyMsg))
	}

	itemW := w - 4
	lines := []string{titleStyle.MarginTop(1).Render(title)}
	if isCard {
		itemW = max(20, w-6)
		lines = []string{titleStyle.Render(title), dimStyle.Render(strings.Repeat("─", max(1, w-4)))}
	}
	for i := m.viewportStart; i < min(len(items), m.viewportStart+visible); i++ {
		text := runewidth.Truncate(items[i], itemW, "...")
		if i == cursor {
			lines = append(lines, accentStyle.Render("> "+text))
		} else {
			lines = append(lines, "  "+text)
		}
	}
	return frame(lipgloss.JoinVertical(lipgloss.Left, lines...))
}

func (m SearchModel) renderSources() string {
	indices := m.filteredProviderIndices()
	items := make([]string, len(indices))
	for i, idx := range indices {
		check := "[ ]"
		if m.providerToggles[idx] {
			check = "[󰄲]"
		}
		items[i] = fmt.Sprintf("%s %s", check, m.providers[idx].Name())
	}
	var title string
	if m.filterQuery != "" {
		title = fmt.Sprintf("󰖟 Nguồn (lọc: %s):", m.filterQuery)
	} else {
		title = "󰖟 Chọn nguồn:"
	}
	return m.renderList(title, "Không tìm thấy nguồn nào.", items, m.sourceCursor)
}

func cleanTitle(title, provider string) string {
	if provider != "" {
		suffix := fmt.Sprintf(" (%s)", strings.ToLower(provider))
		if strings.HasSuffix(strings.ToLower(title), suffix) {
			return title[:len(title)-len(suffix)]
		}
	}
	return title
}

func (m SearchModel) renderFilterModal() string {
	blue := lipgloss.Color("4")
	boxStyle := cardStyle.BorderForeground(blue).Padding(1, 2)

	var b strings.Builder
	b.WriteString(titleStyle.Foreground(blue).Render("󰈲 BỘ LỌC TÌM KIẾM"))
	b.WriteString("\n\n")

	filterRow := func(row int, label, value string) string {
		line := label + "< " + value + " >"
		if m.filterCursor == row {
			return accentStyle.Render("► ") + titleStyle.Render(line)
		}
		return "   " + line
	}

	b.WriteString(filterRow(filterRowStatus, "Trạng thái:  ", filterStatusOptions[m.filterStatus]))
	b.WriteString("\n")
	b.WriteString(filterRow(filterRowSort, "Sắp xếp:     ", filterSortOptions[m.filterSort]))
	b.WriteString("\n")
	b.WriteString(filterRow(filterRowGenre, "Thể loại:    ", filterGenreOptions[m.filterGenre]))
	b.WriteString("\n\n")

	btnApply := "[ Áp dụng (Enter) ]"
	btnReset := "[ Đặt lại (Reset) ]"
	if m.filterCursor == filterRowApply {
		btnApply = titleStyle.Render(btnApply)
	}
	if m.filterCursor == filterRowReset {
		btnReset = titleStyle.Render(btnReset)
	}
	b.WriteString(fmt.Sprintf("  %s    %s\n\n", btnApply, btnReset))

	b.WriteString(dimStyle.Render("[←/→] Đổi giá trị   [↑/↓] Chọn dòng   [esc] Đóng"))

	return boxStyle.Render(b.String())
}

func (m SearchModel) renderSearchResults() string {
	rows := m.results
	// Only the rows in view are formatted; the feed grows to thousands.
	items := make([]string, len(rows))
	end := min(len(rows), m.viewportStart+m.listVisibleItems())
	for i := m.viewportStart; i < end; i++ {
		r := rows[i]
		items[i] = cleanTitle(r.Title, r.Provider)
		if r.Provider != "" {
			items[i] = fmt.Sprintf("%s (%s)", items[i], strings.ToLower(r.Provider))
		}
	}
	var title string
	switch m.listMode {
	case resultsLatest:
		title = fmt.Sprintf("󰑓 Truyện Mới Cập Nhật (%d/%d):", m.cursor+1, len(rows))
	case resultsFilter:
		title = fmt.Sprintf("󰈲 Kết quả lọc (%d/%d):", m.cursor+1, len(rows))
	default:
		title = fmt.Sprintf("Kết quả cho \"%s\" (%d/%d):", m.currentQuery, m.cursor+1, len(rows))
	}
	if m.loadingMore {
		title += " đang tải thêm..."
	}
	return m.renderList(title, "", items, m.cursor)
}

func (m SearchModel) renderFavorites() string {
	indices := m.filteredFavIndices()
	items := make([]string, len(indices))
	for i, idx := range indices {
		fav := m.favorites[idx]
		t := cleanTitle(fav.Title, fav.Provider)
		if fav.Provider != "" {
			items[i] = fmt.Sprintf("%s (%s)", t, strings.ToLower(fav.Provider))
		} else {
			items[i] = t
		}
	}
	var emptyMsg string
	if m.filterQuery != "" {
		emptyMsg = "Không tìm thấy truyện yêu thích."
	} else {
		emptyMsg = "Chưa có truyện yêu thích nào."
	}
	title := fmt.Sprintf(" Truyện Yêu Thích (%d):", len(indices))
	if len(indices) > 0 {
		title = fmt.Sprintf(" Truyện Yêu Thích (%d/%d):", m.cursor+1, len(indices))
	}
	return m.renderList(title, emptyMsg, items, m.cursor)
}

func (m SearchModel) renderHistory() string {
	indices := m.filteredHistoryIndices()
	items := make([]string, len(indices))
	for i, idx := range indices {
		h := m.history[idx]
		title := cleanTitle(h.MangaTitle, h.Provider)
		if title == "" {
			title = h.MangaID
		}
		items[i] = fmt.Sprintf("%s - %s (Trang %d)", title, historyChapterLabel(h), h.PageIndex+1)
	}
	var emptyMsg string
	if m.filterQuery != "" {
		emptyMsg = "Không tìm thấy lịch sử đọc."
	} else {
		emptyMsg = "Chưa có lịch sử đọc nào."
	}
	title := fmt.Sprintf(" Lịch Sử Đọc (%d):", len(indices))
	if len(indices) > 0 {
		title = fmt.Sprintf(" Lịch Sử Đọc (%d/%d):", m.cursor+1, len(indices))
	}
	return m.renderList(title, emptyMsg, items, m.cursor)
}

func (m SearchModel) renderFooter() string {
	pill := func(key, desc string) string {
		return "[" + accentStyle.Render(key) + "] " + dimStyle.PaddingRight(1).Render(desc)
	}

	switch m.view {
	case viewFilters:
		return wrapItems(m.width, "",
			pill("←/→", "Đổi giá trị"),
			pill("↑/↓", "Chọn dòng"),
			pill("enter", "Áp dụng"),
			pill("esc", "Đóng"),
			pill("^c", "Thoát"),
		)
	case viewSources:
		return wrapItems(m.width, "",
			pill("space", "Bật/Tắt"),
			pill("↑/↓", "Di chuyển"),
			pill("esc", "Quay lại"),
			pill("^c", "Thoát"),
		)
	case viewFavorites, viewHistory:
		return wrapItems(m.width, "",
			pill("enter", "Mở đọc"),
			pill("↑/↓", "Chọn"),
			pill("tab", "Chuyển tab"),
			pill("^d", "Xóa"),
			pill("esc", "Quay lại"),
			pill("^c", "Thoát"),
		)
	default:
		return wrapItems(m.width, "",
			pill("enter", "Mở đọc"),
			pill("↑/↓", "Chọn"),
			pill("tab", "Chuyển tab"),
			pill("/f", "Bộ lọc"),
			pill("/src", "Nguồn"),
			pill("^c", "Thoát"),
		)
	}
}

func boxColor(val string) color.Color {
	if strings.HasPrefix(strings.TrimSpace(val), "/") {
		return lipgloss.Color("5")
	}
	return lipgloss.Color("6")
}

// historyChapterLabel names the chapter of a history entry: "Ch. 12" for a
// bare number, the stored label as is ("Chương 12"), or, for old entries
// saved without one, the last segment of the chapter ID (a path or URL).
func historyChapterLabel(h storage.ReadHistory) string {
	label := strings.TrimSpace(h.ChapterNumber)
	if label == "" {
		label = path.Base(strings.TrimRight(h.ChapterID, "/"))
		if label == "." || label == "/" {
			label = h.ChapterID
		}
		return runewidth.Truncate(label, 30, "...")
	}
	if r := []rune(label)[0]; r >= '0' && r <= '9' {
		return "Ch. " + label
	}
	return label
}

// wrapItems lays items out left to right and starts a new line when the
// next one would not fit in width, so the line never widens the screen.
// The screen is centered on its widest line; a fixed-width tab bar or
// footer pushed it off terminals narrower than that line.
func wrapItems(width int, sep string, items ...string) string {
	var lines []string
	line := ""
	for _, item := range items {
		if line != "" && lipgloss.Width(line+sep+item) > width {
			lines = append(lines, line)
			line = ""
		}
		if line == "" {
			line = item
		} else {
			line += sep + item
		}
	}
	return lipgloss.JoinVertical(lipgloss.Center, append(lines, line)...)
}

// renderTabBar draws the tabs, wrapped to the terminal width.
func (m SearchModel) renderTabBar() string {
	// Same order as the searchView constants.
	tabs := []string{"[󰑓 Mới cập nhật]", "[ Yêu thích]", "[ Lịch sử]", "[󰖟 Nguồn]", "[󰈲 Bộ lọc]"}
	for i, label := range tabs {
		if i == int(m.view) {
			tabs[i] = accentStyle.Render(label)
		} else {
			tabs[i] = dimStyle.Render(label)
		}
	}
	return wrapItems(m.width, " ", tabs...)
}

// headerNotice is the line under the tabs: a system message or a warning
// about failed sources ("" when there is none).
func (m SearchModel) headerNotice() string {
	if m.systemMsg != "" {
		sysStyle := accentStyle.Bold(false).MarginTop(1).Width(min(m.width, lipgloss.Width(m.systemMsg)))
		return sysStyle.Render(m.systemMsg)
	}
	if len(m.providerErrors) > 0 && !m.isSearching && (m.view == viewFeed || m.view == viewFilters) && m.err == nil && len(m.results) > 0 {
		failed := slices.Sorted(maps.Keys(m.providerErrors))
		total := len(m.providerCounts)
		ok := total - len(failed)
		wmsg := runewidth.Truncate(fmt.Sprintf("󰀦 %s lỗi (%d/%d nguồn)", strings.Join(failed, ", "), ok, total), m.width, "…")
		return warnStyle.MarginTop(1).Render(wmsg)
	}
	return ""
}
