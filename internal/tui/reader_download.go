package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/export"
	"github.com/KabosuNeko/Futon/internal/tui/imgrender"
)

const kittyClearSeq = "\x1b_Ga=d,q=2;\x1b\\"

func downloadOne(provider api.MangaProvider, chapterID string, urls []string, index int) tea.Cmd {
	return func() tea.Msg {
		data, fresh, err := api.DownloadReaderPage(context.Background(), provider, chapterID, urls, index)
		if err != nil {
			return downloadProgressMsg{index: index, chapterID: chapterID, urls: fresh, err: fmt.Errorf("tải ảnh %d: %w", index+1, err)}
		}
		return downloadProgressMsg{data: data, index: index, chapterID: chapterID, urls: fresh}
	}
}

func renderPage(r imgrender.Renderer, imgData []byte, index int, chapterID string, gen, rows int) tea.Cmd {
	return func() tea.Msg {
		img, err := r.RenderInBox(imgData, 0, rows)
		if err != nil {
			return renderDoneMsg{index: index, chapterID: chapterID, gen: gen, err: fmt.Errorf("render trang %d: %w", index+1, err)}
		}
		return renderDoneMsg{index: index, chapterID: chapterID, gen: gen, img: img}
	}
}

// preloadNextChapter fetches the next chapter's pages before the user asks.
func preloadNextChapter(nextID string, provider api.MangaProvider) tea.Cmd {
	return func() tea.Msg {
		ctx := context.Background()
		urls, err := api.ReaderPages(ctx, provider, nextID)
		if err != nil {
			return PreloadCompleteMsg{ChapID: nextID}
		}

		// Two pages make the first flip instant without fetching the chapter.
		preloadCount := min(2, len(urls))

		images := make([][]byte, 0, preloadCount)
		for i := 0; i < preloadCount; i++ {
			data, err := api.DownloadPage(ctx, provider, nextID, urls[i])
			if err != nil {
				break
			}
			images = append(images, data)
		}

		if len(images) == 0 {
			return PreloadCompleteMsg{ChapID: nextID}
		}
		return PreloadCompleteMsg{
			ChapID: nextID,
			URLs:   urls,
			Images: images,
		}
	}
}

func chapterNavCmd(chapterID, mangaID, mangaTitle string, allChapterIDs, allChapterNumbers []string, chapterIndex, startPage int) tea.Cmd {
	chapterNumber := ""
	if chapterIndex >= 0 && chapterIndex < len(allChapterNumbers) {
		chapterNumber = allChapterNumbers[chapterIndex]
	}
	return func() tea.Msg {
		return ViewChapterMsg{
			MangaID:           mangaID,
			MangaTitle:        mangaTitle,
			ChapterID:         chapterID,
			ChapterNumber:     chapterNumber,
			AllChapterIDs:     allChapterIDs,
			AllChapterNumbers: allChapterNumbers,
			ChapterIndex:      chapterIndex,
			StartPageIndex:    startPage,
		}
	}
}

// clearScreenCmd deletes every terminal image and repaints the screen blank so
// the next rendered screen is not ghosted by stale image pixels.
func clearScreenCmd() tea.Cmd {
	return tea.Raw(kittyClearSeq + "\x1b[H\x1b[2J")
}

// saveImageCmd saves page index of the chapter; data is the page on screen,
// saved as is unless the source shows reduced images in the reader.
func saveImageCmd(provider api.MangaProvider, chapterID string, data []byte, mangaTitle, chapterNumber string, index int) tea.Cmd {
	return func() tea.Msg {
		if api.HasReducedPages(provider) {
			var err error
			if data, err = originalPage(provider, chapterID, index); err != nil {
				return imageSavedMsg{err: fmt.Errorf("tải ảnh gốc: %w", err)}
			}
		}
		dir, err := export.GetDefaultExportDir()
		if err != nil {
			return imageSavedMsg{err: fmt.Errorf("tạo thư mục download: %w", err)}
		}

		stem := export.FileStem(mangaTitle, chapterNumber)
		ext := export.DetectImageExt(data)
		path := filepath.Join(dir, fmt.Sprintf("%s_Pg%d.%s", stem, index+1, ext))

		// If filename exists, append suffix up to 999 before giving up.
		for suffix := 1; suffix < 1000; suffix++ {
			if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
				break
			}
			path = filepath.Join(dir, fmt.Sprintf("%s_Pg%d_%d.%s", stem, index+1, suffix, ext))
		}

		if err := os.WriteFile(path, data, 0o644); err != nil {
			return imageSavedMsg{err: fmt.Errorf("ghi file ảnh: %w", err)}
		}
		return imageSavedMsg{path: path}
	}
}

func originalPage(provider api.MangaProvider, chapterID string, index int) ([]byte, error) {
	ctx := context.Background()
	urls, err := provider.FetchPages(ctx, chapterID)
	if err != nil {
		return nil, err
	}
	if index >= len(urls) {
		return nil, fmt.Errorf("chapter chỉ có %d trang", len(urls))
	}
	return api.DownloadPage(ctx, provider, chapterID, urls[index])
}
