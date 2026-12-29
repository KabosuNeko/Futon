package tui

import (
	"context"
	"fmt"
	"image"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/storage"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

type downloadProgressMsg struct {
	index     int
	chapterID string
	err       error
	data      []byte
	urls      []string // new links for the whole chapter, when the old ones expired
}

type renderDoneMsg struct {
	index     int
	chapterID string
	// gen is the reader's renderGen when the render started.
	gen int
	img imgrender.RenderedImage
	err error
	// Webtoon-mode renders (windowed) also carry the scaled page, the scroll
	// that was asked for, the clamped scroll that was rendered and the page
	// height in rows.
	windowed  bool
	scaled    image.Image
	requested int
	scroll    int
	totalRows int
}

type PreloadCompleteMsg struct {
	ChapID string
	URLs   []string
	Images [][]byte
}

type preloadTransitionReadyMsg struct{}

type imageSavedMsg struct {
	path string
	err  error
}

type ReaderModel struct {
	// ctx covers the downloads of the open chapter; cancel stops them when the
	// chapter is left.
	ctx    context.Context
	cancel context.CancelFunc

	mangaID           string
	mangaTitle        string
	coverURL          string // saved with history, for the /his preview
	chapterNumber     string
	chapterID         string
	allChapterIDs     []string
	allChapterNumbers []string
	chapterIndex      int
	provider          api.MangaProvider
	urls              []string
	imageData         [][]byte
	imageCache        map[int]imgrender.RenderedImage
	// renderGen counts cache resets; a render started before one is dropped.
	renderGen     int
	rendering     map[int]struct{} // pages ahead being rendered
	cacheOrder    []int
	currentIdx    int
	startPage     int
	downloadOrder []int
	downloadPos   int
	downloading   map[int]struct{}
	// failed holds pages whose download or decode failed; the reader shows
	// the error on that page only and `r` retries it.
	failed           map[int]error
	renderer         imgrender.Renderer
	frames           *frameOrder
	downloaded       int
	total            int
	step             readerStep
	isLoading        bool
	isPreloadingNext bool
	preloadedChapID  string
	preloadedURLs    []string
	preloadedImages  [][]byte
	// preloadTried is the next chapter a preload was started for, so a failed
	// preload is not retried on every page flip.
	preloadTried string
	flashMsg     string
	pageInput    string // page number being typed
	hideFooter   bool
	// Webtoon (fit-width) mode, see reader_webtoon.go.
	fitWidth  bool
	scrollRow int
	scaled    *scaledPage
	// nextScaled keeps the prefetched next page so it is not decoded again.
	nextScaled *scaledPage
	window     windowFrame
	err        error
	width      int
	height     int
	lastFrame  string
	// lastPage is the pixels of the Sixel page on screen, empty for none.
	lastPage image.Rectangle
	// exited is set by esc: renders still in flight and resizes routed here
	// afterwards must not draw on the chapter list or the search screen.
	exited bool
}

type readerStep int

const (
	// In order: FetchURLs, Download, Read; LoadingNext while another chapter
	// opens; Error can end any of them.
	stepFetchURLs readerStep = iota
	stepDownload
	stepRead
	stepLoadingNext
	stepError
)

func NewReaderModel(mangaID, mangaTitle, chapterID, chapterNumber string, allChapterIDs []string, chapterIndex, startPage int, provider api.MangaProvider) ReaderModel {
	ctx, cancel := context.WithCancel(context.Background())
	return ReaderModel{
		ctx:           ctx,
		cancel:        cancel,
		mangaID:       mangaID,
		mangaTitle:    mangaTitle,
		chapterID:     chapterID,
		chapterNumber: chapterNumber,
		allChapterIDs: allChapterIDs,
		chapterIndex:  chapterIndex,
		startPage:     startPage,
		provider:      provider,
		renderer:      imgrender.New(),
		frames:        new(frameOrder),
		imageCache:    make(map[int]imgrender.RenderedImage),
		downloading:   make(map[int]struct{}),
		failed:        make(map[int]error),
		rendering:     make(map[int]struct{}),
		step:          stepFetchURLs,
		width:         80,
		height:        24,
	}
}

// closedReader shows nothing; it holds the saved choices for the first chapter
// that is opened from it.
func closedReader(ud *storage.UserData) ReaderModel {
	return ReaderModel{fitWidth: ud.ReaderFitWidth, hideFooter: ud.ReaderHideFooter}
}

// open returns a reader for the chapter that msg asks for. Webtoon mode and
// hidden hints stay as they are in m, the reader before it. The size is 0x0
// while the terminal has not told it.
func (m ReaderModel) open(msg ViewChapterMsg, provider api.MangaProvider, coverURL string, renderer imgrender.Renderer, width, height int) ReaderModel {
	next := NewReaderModel(msg.MangaID, msg.MangaTitle, msg.ChapterID, msg.ChapterNumber, msg.AllChapterIDs, msg.ChapterIndex, msg.StartPageIndex, provider)
	next.allChapterNumbers = msg.AllChapterNumbers
	next.coverURL = coverURL
	next.renderer = renderer
	next.fitWidth, next.hideFooter = m.fitWidth, m.hideFooter
	if width > 0 && height > 0 {
		next.width, next.height = width, height
	}
	return next
}

// readerFirstFrameDelay gives the renderer one frame to paint the reader's
// blank view before the first raw frame is submitted. The first flush after
// switching away from a non-blank screen erases the whole screen; a frame
// submitted in that same tick would be wiped. Later frames are safe because
// the renderer settles once the blank view repeats.
const readerFirstFrameDelay = 30 * time.Millisecond

type readerFirstFrameMsg struct{}

func (m ReaderModel) Init() tea.Cmd {
	return tea.Batch(
		fetchPagesCmd(m.ctx, m.provider, m.chapterID),
		tea.Tick(readerFirstFrameDelay, func(time.Time) tea.Msg { return readerFirstFrameMsg{} }),
	)
}

// Update wraps message handling with the reader's out-of-band frame painting:
// whenever the frame content changes, a tea.Raw command repaints the whole
// frame (see View in reader_view.go for why).
func (m ReaderModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	newM, cmd := m.update(msg)
	// A reader that was left must not paint over the screen after it.
	if newM.exited {
		return newM, cmd
	}
	if frame := newM.frameContent(); frame != "" && frame != newM.lastFrame {
		cmd = tea.Batch(cmd, newM.paintCmd(frame))
	}
	return newM, cmd
}

func (m ReaderModel) update(msg tea.Msg) (ReaderModel, tea.Cmd) {
	if m.step == stepLoadingNext {
		switch msg.(type) {
		case pagesLoadedMsg, downloadProgressMsg, renderDoneMsg:
			return m, nil // late reply for the chapter being left
		}
	}
	switch msg := msg.(type) {
	case tea.MouseMsg:
		if m.exited {
			return m, nil
		}
		return m.handleMouseMsg(msg)
	case tea.KeyMsg:
		if m.exited && msg.String() != "ctrl+c" {
			return m, nil
		}
		return m.handleKeyMsg(msg)
	case pagesLoadedMsg:
		return m.handleChapterImages(msg)
	case downloadProgressMsg:
		return m.handleDownloadProgress(msg)
	case renderDoneMsg:
		return m.handleRenderDone(msg)
	case PreloadCompleteMsg:
		return m.handlePreloadComplete(msg)
	case preloadTransitionReadyMsg:
		return m.handlePreloadTransitionReady(msg)
	case imageSavedMsg:
		return m.handleImageSaved(msg)
	case exportNoticeMsg:
		m.flashMsg = string(msg)
		return m, nil
	case clearFlashMsg:
		m.flashMsg = ""
		return m, nil
	case storageSavedMsg:
		if msg.err != nil {
			m.flashMsg = fmt.Sprintf("Lỗi lưu cài đặt: %v", msg.err)
			return m, clearFlashAfter(3 * time.Second)
		}
		return m, nil
	case tea.WindowSizeMsg:
		return m.handleWindowSize(msg)
	case rendererMsg:
		m.renderer = msg.renderer
		for i := range m.failed {
			if len(m.imageData[i]) > 0 {
				delete(m.failed, i) // only the old renderer could not draw it
			}
		}
		m.lastFrame, m.lastPage = "", image.Rectangle{}
		return m.renderAgain()
	case readerFirstFrameMsg:
		// Force a repaint: a frame emitted before this tick may have been
		// erased by the renderer's transition flush.
		m.lastPage = image.Rectangle{}
		return m, m.paintCmd(m.frameContent())
	}
	return m, nil
}
