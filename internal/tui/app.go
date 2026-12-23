package tui

import (
	"fmt"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/storage"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
	"github.com/KabosuNeko/Futon/internal/updater"
	uv "github.com/charmbracelet/ultraviolet"
)

type ViewMangaMsg struct {
	MangaID      string
	Title        string
	ProviderName string
	CoverURL     string
	// ResumeChapterID opens this chapter in the reader as soon as the
	// chapter list loads (used when continuing from history).
	ResumeChapterID string
}

type BackToSearchMsg struct{}

type ViewChapterMsg struct {
	MangaID           string
	MangaTitle        string
	ChapterID         string
	ChapterNumber     string
	AllChapterIDs     []string
	AllChapterNumbers []string
	ChapterIndex      int
	StartPageIndex    int
}

type BackToChaptersMsg struct{}

type UpdateAvailableMsg struct {
	Version string
	// PackageUpdate updates futon when a package manager installed it; "" when
	// `futon update` does.
	PackageUpdate string
}

// RequestUpdateMsg asks for a manual update check (/update). Installing is
// left to the `futon update` CLI: it may prompt for sudo, which does not
// belong inside the TUI.
type RequestUpdateMsg struct{}

// chaptersReadyMsg switches the app to the chapter list after the search
// cover has been cleared from the terminal.
type chaptersReadyMsg struct{}

type UpdateCheckedMsg struct {
	Available     bool
	Version       string
	PackageUpdate string // as in UpdateAvailableMsg
	Err           error
}

type appState int

const (
	stateSearch appState = iota
	stateChapters
	stateReader
)

type AppModel struct {
	state           appState
	search          SearchModel
	chapter         ChapterListModel
	reader          ReaderModel
	providers       []api.MangaProvider
	currentProvider api.MangaProvider

	appVersion      string
	updateAvailable bool
	updateVersion   string
	packageUpdate   string // as in UpdateAvailableMsg

	// Last known terminal size, handed to screens created after the resize.
	width, height int
	// Saved reader choices (webtoon mode, hidden hints) for the first reader.
	readerFitWidth   bool
	readerHideFooter bool

	kittyReply  bool   // the terminal said it knows Kitty graphics
	imageNotice string // the notice shown when no image can be drawn

	startCmd tea.Cmd // opens the last manga (futon continue); nil otherwise
}

func NewAppModel(version string) AppModel {
	providers := []api.MangaProvider{
		api.NewMangaDexProvider(),
		api.NewTruyenQQProvider(),
		api.NewBaoTangTruyenProvider(),
		api.NewCuuTruyenProvider(),
	}

	// Fold entries of merged sources into their successor before anything
	// reads them; failing here only means old entries stay as they were.
	_ = storage.MigrateEntries(migrateLegacyEntry)

	search := NewSearchModel(providers)
	// Restore saved choices; an unreadable file just keeps the defaults.
	ud, err := storage.LoadUserData()
	if err != nil {
		ud = &storage.UserData{}
	}
	if ud.ChapterLang != "" {
		search.setChapterLanguage(ud.ChapterLang)
	}

	return AppModel{
		state:            stateSearch,
		search:           search,
		providers:        providers,
		currentProvider:  providers[0],
		appVersion:       version,
		readerFitWidth:   ud.ReaderFitWidth,
		readerHideFooter: ud.ReaderHideFooter,
	}
}

func (m AppModel) Init() tea.Cmd {
	cmds := []tea.Cmd{m.search.Init(), checkForUpdateCmd(m.appVersion), m.startCmd}
	if imgrender.CanAsk() {
		cmds = append(cmds, tea.RequestImageSupport)
	}
	return tea.Batch(cmds...)
}

// ContinueReading makes the app start in the most recently read manga. It
// reports false when there is no reading history.
func (m AppModel) ContinueReading() (AppModel, bool, error) {
	history, err := storage.LoadAllHistory()
	if err != nil || len(history) == 0 {
		return m, false, err
	}
	last := history[0]
	next, cmd := m.Update(ViewMangaMsg{
		MangaID:         last.MangaID,
		Title:           last.MangaTitle,
		ProviderName:    last.Provider,
		CoverURL:        last.CoverURL,
		ResumeChapterID: last.ChapterID,
	})
	m = next.(AppModel)
	m.startCmd = cmd
	if m.chapter.mangaID != "" { // empty when the source no longer exists
		m.state = stateChapters
	}
	return m, true, nil
}

// rendererMsg replaces the renderer that was picked from the environment.
type rendererMsg struct{ renderer imgrender.Renderer }

func (m AppModel) setRenderer(msg rendererMsg) (AppModel, tea.Cmd) {
	var cmd tea.Cmd
	if m.state == stateSearch {
		var sm tea.Model
		sm, cmd = m.search.Update(msg)
		m.search = sm.(SearchModel)
	} else {
		m.search, cmd = m.search.update(msg) // paints nothing over the other screen
	}
	cmds := []tea.Cmd{cmd}
	if m.state == stateReader {
		rm, cmd := m.reader.Update(msg)
		m.reader = rm.(ReaderModel)
		cmds = append(cmds, cmd)
	}
	none, _ := msg.renderer.(imgrender.None)
	if none.Reason != "" || m.imageNotice != "" && m.search.systemMsg == m.imageNotice {
		m, cmd = m.showNotice(none.Reason)
		cmds = append(cmds, cmd)
	}
	m.imageNotice = none.Reason
	return m, tea.Batch(cmds...)
}

func checkForUpdateCmd(currentVersion string) tea.Cmd {
	return func() tea.Msg {
		available, version, err := updater.CheckForUpdate(currentVersion)
		if err != nil || !available {
			return nil
		}
		return UpdateAvailableMsg{Version: version, PackageUpdate: updater.PackageUpdateCommand()}
	}
}

func checkUpdateForManualCmd(currentVersion string) tea.Cmd {
	return func() tea.Msg {
		available, version, err := updater.CheckForUpdate(currentVersion)
		return UpdateCheckedMsg{Available: available, Version: version, PackageUpdate: updater.PackageUpdateCommand(), Err: err}
	}
}

// updateHint tells how to install a new version.
func updateHint(packageUpdate string) string {
	if packageUpdate != "" {
		return fmt.Sprintf("Dùng trình quản lý gói: `%s`.", packageUpdate)
	}
	return "Thoát rồi chạy `futon update` để cài."
}

func (m AppModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		sm, sc := m.search.Update(msg)
		m.search = sm.(SearchModel)
		cm, cc := m.chapter.Update(msg)
		m.chapter = cm.(ChapterListModel)
		if m.state != stateReader {
			return m, tea.Batch(sc, cc) // a new reader is given the size
		}
		rm, rc := m.reader.Update(msg)
		m.reader = rm.(ReaderModel)
		return m, tea.Batch(sc, cc, rc)

	case uv.KittyGraphicsEvent:
		// Only the support query gets a reply: every other command has q=2.
		m.kittyReply = m.kittyReply || string(msg.Payload) == "OK"
		return m, nil

	case tea.ImageSupportMsg:
		imgrender.SetCellSize(msg.CellWidth, msg.CellHeight)
		kittyReply := m.kittyReply
		return m, func() tea.Msg { return rendererMsg{imgrender.Detect(msg.Protocol, kittyReply)} }

	case rendererMsg:
		return m.setRenderer(msg)

	case ViewMangaMsg:
		provider, ok := m.findProvider(msg.ProviderName)
		if !ok {
			// A favorite/history entry from a source that was removed (e.g.
			// OTruyen): its ID means nothing to the remaining providers.
			reload := m.search.reloadEmptyFeed()
			m, cmd := m.showNotice(fmt.Sprintf("Nguồn %s không còn được hỗ trợ.", msg.ProviderName))
			return m, tea.Batch(reload, cmd)
		}
		m.currentProvider = provider
		m.chapter = NewChapterListModel(msg.MangaID, msg.Title, m.currentProvider)
		m.chapter.setSize(m.width, m.height)
		m.chapter.resumeChapterID = msg.ResumeChapterID
		m.chapter.coverURL = msg.CoverURL
		// Clear the preview cover while the search view is still current, then
		// switch state: a clear emitted after the switch would sit on top of the
		// freshly rendered chapter list.
		return m, tea.Batch(
			tea.Sequence(
				m.search.clearCoverCmd(),
				func() tea.Msg { return chaptersReadyMsg{} },
			),
			setFavoriteCoverCmd(msg.MangaID, provider.Name(), msg.CoverURL),
		)

	case chaptersReadyMsg:
		m.state = stateChapters
		return m, m.chapter.Init()

	case BackToSearchMsg:
		m.state = stateSearch
		return m, tea.Batch(m.search.reloadEmptyFeed(), m.search.repaintCoverCmd())

	case ViewChapterMsg:
		// Keep the reader choices across chapters: the previous reader holds
		// the latest ones (w or ctrl+h may have been pressed since launch).
		if m.reader.renderer != nil {
			m.readerFitWidth = m.reader.fitWidth
			m.readerHideFooter = m.reader.hideFooter
		}
		m.state = stateReader
		m.reader = NewReaderModel(msg.MangaID, msg.MangaTitle, msg.ChapterID, msg.ChapterNumber, msg.AllChapterIDs, msg.ChapterIndex, msg.StartPageIndex, m.currentProvider)
		m.reader.allChapterNumbers = msg.AllChapterNumbers
		m.reader.coverURL = m.chapter.coverURL
		m.reader.renderer = m.search.renderer
		m.reader.fitWidth = m.readerFitWidth
		m.reader.hideFooter = m.readerHideFooter
		if m.width > 0 && m.height > 0 {
			m.reader.width, m.reader.height = m.width, m.height
		}
		return m, m.reader.Init()

	case resultsMsg, coverDebounceMsg, coverRenderedMsg, coverFoundMsg:
		// The feed keeps loading behind the other screens. update, unlike
		// Update, paints nothing over them.
		if m.state != stateSearch {
			var cmd tea.Cmd
			m.search, cmd = m.search.update(msg)
			return m, cmd
		}

	case exportWaitTickMsg:
		cm, cmd := m.chapter.Update(msg)
		m.chapter = cm.(ChapterListModel)
		return m, cmd

	case batchExportMsg, cbzExportedMsg:
		// Export progress belongs to the chapter list even while reading; the
		// result goes to the screen the user is looking at.
		cm, cmd := m.chapter.Update(msg)
		m.chapter = cm.(ChapterListModel)
		batch, isBatch := msg.(batchExportMsg)
		if m.state == stateChapters || isBatch && (!batch.final || batch.mangaID != m.chapter.mangaID) {
			return m, cmd
		}
		text := m.chapter.flashMsg
		m.chapter.flashMsg = ""
		next, paint := m.Update(exportNoticeMsg(text))
		return next, tea.Batch(cmd, paint)

	case clearFlashMsg:
		// The screen that set the flash may be hidden by now.
		m.search.flashMsg = ""
		m.chapter.flashMsg = ""

	case BackToChaptersMsg:
		m.state = stateChapters
		m.chapter.reloadHistory() // the reader just saved a new position
		return m, nil

	case UpdateAvailableMsg:
		m.updateAvailable = true
		m.updateVersion = msg.Version
		m.packageUpdate = msg.PackageUpdate
		return m, nil

	case RequestUpdateMsg:
		if m.state != stateSearch {
			return m, nil
		}
		if m.appVersion == "dev" {
			return m, checkUpdateForManualCmd(m.appVersion) // only looks for a package manager
		}
		m, cmd := m.showNotice("Đang kiểm tra cập nhật...")
		return m, tea.Batch(cmd, checkUpdateForManualCmd(m.appVersion))

	case UpdateCheckedMsg:
		if m.appVersion == "dev" {
			if msg.PackageUpdate != "" {
				return m.showNotice("Bản này được cài bằng gói. " + updateHint(msg.PackageUpdate))
			}
			return m.showNotice("Bản dev (build từ source): chạy `futon update` để cài bản release mới nhất.")
		}
		if msg.Err != nil {
			return m.showNotice(fmt.Sprintf("Kiểm tra cập nhật lỗi: %v", msg.Err))
		}
		if !msg.Available {
			return m.showNotice("Đã là bản mới nhất.")
		}
		m.updateAvailable = true
		m.updateVersion = msg.Version
		m.packageUpdate = msg.PackageUpdate
		return m.showNotice(fmt.Sprintf("Có bản %s. %s", msg.Version, updateHint(msg.PackageUpdate)))

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c":
			// The reader owns its quit path (save + flush history first).
			if m.state == stateReader {
				rm, cmd := m.reader.Update(msg)
				m.reader = rm.(ReaderModel)
				return m, cmd
			}
			return m, tea.Quit
		}
	}

	var newModel tea.Model
	var cmd tea.Cmd
	switch m.state {
	case stateSearch:
		newModel, cmd = m.search.Update(msg)
		m.search = newModel.(SearchModel)
		return m, cmd
	case stateChapters:
		newModel, cmd = m.chapter.Update(msg)
		m.chapter = newModel.(ChapterListModel)
		return m, cmd
	case stateReader:
		newModel, cmd = m.reader.Update(msg)
		m.reader = newModel.(ReaderModel)
		return m, cmd
	default:
		return m, nil
	}
}

// mergedSources maps source names that were folded into another source.
// TruyenGG is a mirror of TruyenQQ (same catalog and paths); FoxTruyen's
// domain was parked and its users had been moved to TruyenGG.
var mergedSources = map[string]string{
	"TruyenGG":  "TruyenQQ",
	"FoxTruyen": "TruyenQQ",
}

// migrateLegacyEntry moves TruyenGG entries to TruyenQQ and turns the
// absolute, mirror-specific URLs that TruyenQQ-family entries used to store
// into the mirror-independent path IDs. FoxTruyen entries are left alone:
// its IDs belong to a different site.
func migrateLegacyEntry(provider, mangaID, chapterID string) (string, string, string) {
	switch provider {
	case "TruyenGG", "TruyenQQ":
		return "TruyenQQ", api.TruyenQQPath(mangaID), api.TruyenQQPath(chapterID)
	}
	return provider, mangaID, chapterID
}

// showNotice puts text above the search lists through the search screen's
// Update, which fits the cover to the shorter card.
func (m AppModel) showNotice(text string) (AppModel, tea.Cmd) {
	if m.state != stateSearch {
		m.search.systemMsg = text
		return m, nil
	}
	sm, cmd := m.search.Update(noticeMsg(text))
	m.search = sm.(SearchModel)
	return m, cmd
}

// findProvider resolves a provider by name. An empty name (entries saved
// before the provider was recorded) falls back to the first provider; an
// unknown name is a source that no longer exists and is reported as missing.
func (m *AppModel) findProvider(name string) (api.MangaProvider, bool) {
	if successor, merged := mergedSources[name]; merged {
		name = successor
	}
	for _, p := range m.providers {
		if p.Name() == name {
			return p, true
		}
	}
	if name == "" && len(m.providers) > 0 {
		return m.providers[0], true
	}
	return nil, false
}

func (m AppModel) View() tea.View {
	var updateBanner string
	if m.updateAvailable && m.state == stateSearch {
		updateBanner = fmt.Sprintf("[!] Đã có bản cập nhật %s. %s", m.updateVersion, updateHint(m.packageUpdate))
	}

	view := ""
	switch m.state {
	case stateSearch:
		view = m.search.View().Content
	case stateChapters:
		view = m.chapter.View().Content
	case stateReader:
		view = m.reader.View().Content
	default:
		view = "Unknown state"
	}

	if updateBanner != "" {
		view = view + "\n" + updateBanner
	}

	return appView(view)
}

// appView wraps rendered content with the terminal features every futon screen needs.
func appView(content string) tea.View {
	v := tea.NewView(content)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
