package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/export"
	"github.com/KabosuNeko/Futon/internal/models"
)

type cbzExportedMsg struct {
	path string
	err  error
}

// exportNoticeMsg shows the result of an export on a screen other than the
// chapter list.
type exportNoticeMsg string

// chapterLabel names a chapter for display, history and file names. HTML
// providers omit chapter numbers (titles only); without this every chapter
// of theirs would export to the same "unknown" file.
func chapterLabel(ch models.Chapter) string {
	if ch.Volume != "" {
		return fmt.Sprintf("Vol. %s Ch. %s", ch.Volume, ch.Number)
	}
	if ch.Number != "" {
		return ch.Number
	}
	if ch.Title != "" {
		return ch.Title
	}
	return "unknown"
}

// exportChapterCBZ downloads every page of a chapter and writes it as a CBZ
// into destDir ("" for the default export directory).
func exportChapterCBZ(ctx context.Context, provider api.MangaProvider, chapterID, mangaTitle, label, destDir string) (string, error) {
	urls, err := provider.FetchPages(ctx, chapterID)
	if err != nil {
		return "", fmt.Errorf("lấy link ảnh: %w", err)
	}
	images, err := api.DownloadChapterPages(ctx, provider, chapterID, urls)
	if err != nil {
		return "", err
	}
	return export.ExportImagesToCBZ(mangaTitle, label, images, destDir)
}

const (
	// exportRateLimitRetries is how often ctrl+a waits out a rate limit for
	// one chapter.
	exportRateLimitRetries = 3
	// maxExportRateLimitWait is the longest such wait. MangaDex counts page
	// lists per minute.
	maxExportRateLimitWait = 2 * time.Minute
)

// exportChapterPatiently is exportChapterCBZ for ctrl+a, whose many requests
// can hit the source's rate limit: it waits as long as the server asks.
func exportChapterPatiently(ctx context.Context, provider api.MangaProvider, chapterID, mangaTitle, label, destDir string) error {
	for retry := 0; ; retry++ {
		_, err := exportChapterCBZ(ctx, provider, chapterID, mangaTitle, label, destDir)
		var limited *api.RateLimitError
		if !errors.As(err, &limited) || retry == exportRateLimitRetries || limited.Wait > maxExportRateLimitWait {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(limited.Wait):
		}
	}
}

func exportChapterCmd(provider api.MangaProvider, chapterID, mangaTitle, chapterNumber string) tea.Cmd {
	return func() tea.Msg {
		path, err := exportChapterCBZ(context.Background(), provider, chapterID, mangaTitle, chapterNumber, "")
		return cbzExportedMsg{path: path, err: err}
	}
}

// batchExportMsg reports a ctrl+a export, one message per chapter; next waits
// for the following one and is nil on the final message.
type batchExportMsg struct {
	mangaID  string
	done     int
	skipped  int // already exported
	failed   []string
	total    int
	destDir  string
	err      error
	canceled bool
	final    bool
	next     tea.Cmd
}

// exportAllChaptersCmd exports every chapter into ~/Downloads/Futon/{Title}/,
// streaming one batchExportMsg per chapter. Chapters exported before are
// skipped, so a cancelled export can continue. Cancelling ctx stops it after the
// chapter in progress.
func exportAllChaptersCmd(ctx context.Context, mangaID string, provider api.MangaProvider, mangaTitle string, chapters []models.Chapter) tea.Cmd {
	return func() tea.Msg {
		baseDir, err := export.GetDefaultExportDir()
		if err != nil {
			baseDir = "."
		}
		mangaDir := filepath.Join(baseDir, export.SanitizeFilename(mangaTitle))
		if err := os.MkdirAll(mangaDir, 0o755); err != nil {
			return batchExportMsg{mangaID: mangaID, final: true, err: fmt.Errorf("tạo thư mục truyện: %w", err)}
		}

		// Buffered for every message, so an abandoned export never blocks.
		updates := make(chan batchExportMsg, len(chapters)+1)
		go func() {
			defer close(updates)
			progress := batchExportMsg{mangaID: mangaID, total: len(chapters), destDir: mangaDir}
			// Chapters with the same file name (oneshots without number or title,
			// "1/2" and "1-2") would otherwise overwrite each other. macOS file
			// names ignore case.
			fileKey := func(label string) string { return strings.ToLower(export.FileStem(mangaTitle, label)) }
			used := make(map[string]bool, len(chapters))
			sameName := make(map[string]int, len(chapters))
			for _, ch := range chapters {
				sameName[fileKey(chapterLabel(ch))]++
			}
			for _, ch := range chapters {
				if ctx.Err() != nil {
					break
				}
				label := chapterLabel(ch)
				for n := 2; used[fileKey(label)]; n++ {
					label = fmt.Sprintf("%s_%d", chapterLabel(ch), n)
				}
				used[fileKey(label)] = true
				// A numbered duplicate may be another chapter's file by now.
				if sameName[fileKey(chapterLabel(ch))] == 1 {
					if _, err := os.Stat(filepath.Join(mangaDir, export.FileStem(mangaTitle, label)+".cbz")); err == nil {
						progress.skipped++
						updates <- progress
						continue
					}
				}
				err := exportChapterPatiently(ctx, provider, ch.ID, mangaTitle, label, mangaDir)
				if ctx.Err() != nil {
					break
				}
				if err != nil {
					progress.failed = append(append([]string(nil), progress.failed...), label)
				} else {
					progress.done++
				}
				updates <- progress
			}
			progress.canceled = ctx.Err() != nil
			progress.final = true
			updates <- progress
		}()
		return waitBatchExport(updates)()
	}
}

func waitBatchExport(updates <-chan batchExportMsg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-updates
		if !ok {
			return nil
		}
		if !msg.final {
			msg.next = waitBatchExport(updates)
		}
		return msg
	}
}

func (m ChapterListModel) handleBatchExport(msg batchExportMsg) (tea.Model, tea.Cmd) {
	if msg.mangaID != m.mangaID {
		return m, msg.next // an export of a manga no longer shown; let it drain
	}
	if !msg.final {
		m.flashMsg = fmt.Sprintf("Đang xuất %d/%d chapters ra CBZ... [esc] Hủy", msg.done+msg.skipped+len(msg.failed), msg.total)
		return m, msg.next
	}

	m.cancelExport = nil
	dir := export.ShortPath(msg.destDir)
	if msg.skipped > 0 {
		dir += fmt.Sprintf(" (bỏ qua %d đã có)", msg.skipped)
	}
	switch {
	case msg.err != nil:
		m.flashMsg = fmt.Sprintf("Lỗi xuất toàn bộ CBZ: %v", msg.err)
	case msg.canceled:
		m.flashMsg = fmt.Sprintf("Đã hủy xuất CBZ (%d/%d chapters xong)", msg.done+msg.skipped, msg.total)
	case len(msg.failed) > 0:
		// Offline, every chapter fails; a full list would push the screen apart.
		failed := strings.Join(msg.failed[:min(5, len(msg.failed))], ", ")
		if extra := len(msg.failed) - 5; extra > 0 {
			failed += fmt.Sprintf(" +%d", extra)
		}
		m.flashMsg = fmt.Sprintf("Đã xuất %d/%d chapters vào %s; lỗi: %s", msg.done, msg.total, dir, failed)
	default:
		m.flashMsg = fmt.Sprintf("Đã xuất %d/%d chapters vào %s", msg.done, msg.total, dir)
	}
	return m, clearFlashAfter(5 * time.Second)
}
