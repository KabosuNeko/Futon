package tui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/KabosuNeko/Futon/internal/api"
	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/KabosuNeko/Futon/internal/storage"
)

// pageProvider serves one page per chapter from base; chapter "bad" fails.
type pageProvider struct {
	pagedProvider
	base string
}

func (p pageProvider) FetchPages(_ context.Context, chapterID string) ([]string, error) {
	return []string{p.base + "/" + chapterID + ".jpg"}, nil
}

// drainBatchExport follows a batch export to its final message.
func drainBatchExport(t *testing.T, cmd tea.Cmd) []batchExportMsg {
	t.Helper()
	var msgs []batchExportMsg
	for cmd != nil {
		msg, ok := cmd().(batchExportMsg)
		if !ok {
			t.Fatalf("unexpected message %T", msg)
		}
		msgs = append(msgs, msg)
		cmd = msg.next
	}
	return msgs
}

func TestExportAllChaptersWritesEachChapterAndReports(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	jpg := []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "bad") {
			http.NotFound(w, r)
			return
		}
		w.Write(jpg)
	}))
	defer srv.Close()

	chapters := []models.Chapter{{ID: "c1", Number: "1"}, {ID: "bad", Number: "2"}, {ID: "c3", Number: "3"}}
	provider := pageProvider{pagedProvider{name: "P"}, srv.URL}
	msgs := drainBatchExport(t, exportAllChaptersCmd(context.Background(), "m1", provider, "Bộ Truyện", chapters))

	if len(msgs) != 4 {
		t.Fatalf("messages = %d, want one per chapter + final", len(msgs))
	}
	if msgs[0].done != 1 || len(msgs[1].failed) != 1 || msgs[2].done != 2 {
		t.Errorf("progress = %+v", msgs[:3])
	}
	if len(msgs[0].failed) != 0 {
		t.Error("an earlier progress message was changed by a later failure")
	}
	final := msgs[3]
	if !final.final || final.done != 2 || strings.Join(final.failed, ",") != "2" || final.canceled {
		t.Fatalf("final = %+v", final)
	}
	for _, name := range []string{"Bộ Truyện_Chap_1.cbz", "Bộ Truyện_Chap_3.cbz"} {
		if _, err := os.Stat(filepath.Join(final.destDir, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	if filepath.Base(final.destDir) != "Bộ Truyện" {
		t.Errorf("destDir = %s, want a folder per manga", final.destDir)
	}
}

func TestExportAllChaptersStopsWhenCancelled(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	chapters := []models.Chapter{{ID: "c1", Number: "1"}, {ID: "c2", Number: "2"}}
	msgs := drainBatchExport(t, exportAllChaptersCmd(ctx, "m1", pageProvider{pagedProvider{name: "P"}, "http://127.0.0.1:1"}, "T", chapters))
	final := msgs[len(msgs)-1]
	if !final.canceled || final.done != 0 {
		t.Errorf("final = %+v, want cancelled with nothing exported", final)
	}
}

func TestBatchExportProgressRoutesToChapterWhileReading(t *testing.T) {
	app := NewAppModel("dev")
	app.chapter = NewChapterListModel("m1", "Title", nil)
	app.chapter.cancelExport = func() {}
	app.state = stateReader
	app.reader = NewReaderModel("m1", "Title", "c1", "1", nil, 0, 0, nil)

	updated, _ := app.Update(batchExportMsg{mangaID: "m1", done: 3, total: 3, final: true, destDir: "/x"})
	app = updated.(AppModel)
	if app.chapter.cancelExport != nil {
		t.Error("final export message did not reach the chapter list")
	}
	if !strings.Contains(app.reader.flashMsg, "3/3") {
		t.Errorf("reader flash = %q", app.reader.flashMsg)
	}
}

func TestChapterEscCancelsRunningExport(t *testing.T) {
	m := NewChapterListModel("m1", "Title", nil)
	canceled := false
	m.cancelExport = func() { canceled = true }

	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	cm := updated.(ChapterListModel)
	if !canceled || cm.cancelExport != nil {
		t.Fatal("esc did not cancel the export")
	}
	if cmd != nil {
		if _, back := cmd().(BackToSearchMsg); back {
			t.Error("esc left the screen instead of only cancelling the export")
		}
	}
}

func TestBatchExportOfAnotherMangaKeepsDraining(t *testing.T) {
	m := NewChapterListModel("other", "Other", nil)
	next := func() tea.Msg { return nil }
	_, cmd := m.Update(batchExportMsg{mangaID: "m1", next: next})
	if cmd == nil {
		t.Error("progress of a manga no longer shown must still be drained")
	}
}

func TestExportAllChaptersKeepsChaptersWithTheSameLabel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01"))
	}))
	defer srv.Close()

	// MangaDex oneshots often have neither a number nor a title.
	chapters := []models.Chapter{{ID: "a"}, {ID: "b"}, {ID: "c", Number: "1"}}
	msgs := drainBatchExport(t, exportAllChaptersCmd(context.Background(), "m1", pageProvider{pagedProvider{name: "P"}, srv.URL}, "T", chapters))
	final := msgs[len(msgs)-1]
	for _, name := range []string{"T_unknown.cbz", "T_unknown_2.cbz", "T_Chap_1.cbz"} {
		if _, err := os.Stat(filepath.Join(final.destDir, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
}

func TestBatchExportFlashCapsFailedList(t *testing.T) {
	m := NewChapterListModel("m1", "T", nil)
	failed := []string{"1", "2", "3", "4", "5", "6", "7"}
	got, _ := m.handleBatchExport(batchExportMsg{mangaID: "m1", final: true, total: 7, failed: failed})
	if flash := got.(ChapterListModel).flashMsg; !strings.HasSuffix(flash, "lỗi: 1, 2, 3, 4, 5 +2") {
		t.Errorf("flash = %q", flash)
	}
}

func TestExportAllChaptersSkipsWhatIsAlreadyThere(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var fetched []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fetched = append(fetched, strings.Trim(r.URL.Path, "/")) // chapters are exported one by one
		w.Write([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01"))
	}))
	defer srv.Close()
	run := func(chapters ...models.Chapter) batchExportMsg {
		fetched = nil
		msgs := drainBatchExport(t, exportAllChaptersCmd(context.Background(), "m1", pageProvider{pagedProvider{name: "P"}, srv.URL}, "T", chapters))
		return msgs[len(msgs)-1]
	}
	c1, c2, c3 := models.Chapter{ID: "c1", Number: "1"}, models.Chapter{ID: "c2", Number: "2"}, models.Chapter{ID: "c3", Number: "3"}
	first := run(c1, c2)
	if first.done != 2 || first.skipped != 0 {
		t.Fatalf("first export = %+v", first)
	}
	// A leftover of an interrupted write is not an exported chapter.
	if err := os.WriteFile(filepath.Join(first.destDir, "T_Chap_3.cbz.tmp-1"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if again := run(c1, c2, c3); again.done != 1 || again.skipped != 2 || strings.Join(fetched, " ") != "c3.jpg" {
		t.Errorf("second export = %+v, fetched %v; want only c3", again, fetched)
	}

	m := NewChapterListModel("m1", "T", nil)
	got, _ := m.handleBatchExport(batchExportMsg{mangaID: "m1", final: true, total: 3, done: 1, skipped: 2, destDir: "/x"})
	if flash := got.(ChapterListModel).flashMsg; !strings.Contains(flash, "bỏ qua 2 đã có") {
		t.Errorf("flash = %q", flash)
	}

	// Oneshots share a name: a new one listed first must not be taken for
	// the one exported under that name before.
	a, b := models.Chapter{ID: "a"}, models.Chapter{ID: "b"}
	run(a)
	if both := run(b, a); both.done != 2 || strings.Join(fetched, " ") != "b.jpg a.jpg" {
		t.Errorf("same names = %+v, fetched %v; want both exported", both, fetched)
	}
}

func TestChaptersWithTheSameNumberStayApart(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01"))
	}))
	defer srv.Close()
	provider := pageProvider{pagedProvider{name: "P"}, srv.URL}
	chapters := []models.Chapter{{ID: "a", Number: "1", Volume: "1"}, {ID: "b", Number: "2"}, {ID: "c", Number: "1", Volume: "2"}}
	export := func() batchExportMsg {
		msgs := drainBatchExport(t, exportAllChaptersCmd(context.Background(), "m1", provider, "T", chapters))
		return msgs[len(msgs)-1]
	}

	first := export()
	for _, name := range []string{"T_Vol. 1 Ch. 1.cbz", "T_Chap_2.cbz", "T_Vol. 2 Ch. 1.cbz"} {
		if _, err := os.Stat(filepath.Join(first.destDir, name)); err != nil {
			t.Errorf("missing %s: %v", name, err)
		}
	}
	if again := export(); again.skipped != 3 {
		t.Errorf("second export = %+v, want all 3 skipped", again)
	}

	m := NewChapterListModel("m1", "T", provider)
	m.loading, m.chapters, m.cursor = false, chapters, 2
	view := m.View().Content
	if !strings.Contains(view, "Vol. 1 Ch. 1 - ") || !strings.Contains(view, "Vol. 2 Ch. 1 - ") {
		t.Errorf("the list does not tell the two chapters apart:\n%s", view)
	}
	_, cmd := m.selectCurrentChapter()
	msg := cmd().(ViewChapterMsg)
	if got := historyChapterLabel(storage.ReadHistory{ChapterNumber: msg.ChapterNumber}); got != "Vol. 2 Ch. 1" || msg.AllChapterNumbers[0] != "Vol. 1 Ch. 1" {
		t.Errorf("history label = %q, reader labels = %v", got, msg.AllChapterNumbers)
	}
}

// limitedProvider answers a number of page lists with a rate limit first.
type limitedProvider struct {
	pageProvider
	limits *int
	wait   time.Duration
	calls  *int
}

func (p limitedProvider) FetchPages(ctx context.Context, chapterID string) ([]string, error) {
	*p.calls++
	if *p.limits > 0 {
		*p.limits--
		return nil, &api.RateLimitError{Wait: p.wait}
	}
	return p.pageProvider.FetchPages(ctx, chapterID)
}

func TestExportAllChaptersWaitsOutARateLimit(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		body := io.NopCloser(strings.NewReader("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01"))
		return &http.Response{StatusCode: http.StatusOK, Body: body}, nil
	})
	synctest.Test(t, func(t *testing.T) {
		chapters := []models.Chapter{{ID: "a", Number: "1"}}
		run := func(ctx context.Context, title string, limits int, wait time.Duration) (final batchExportMsg, calls int, took time.Duration) {
			p := limitedProvider{pageProvider{pagedProvider{name: "P"}, "http://cdn.example"}, &limits, wait, &calls}
			start := time.Now()
			msgs := drainBatchExport(t, exportAllChaptersCmd(ctx, "m1", p, title, chapters))
			return msgs[len(msgs)-1], calls, time.Since(start)
		}

		if got, calls, took := run(t.Context(), "A", 2, time.Minute); got.done != 1 || calls != 3 || took != 2*time.Minute {
			t.Errorf("limited twice: %+v after %d calls in %v, want the chapter after both waits", got, calls, took)
		}
		if got, calls, took := run(t.Context(), "B", 99, maxExportRateLimitWait); len(got.failed) != 1 || calls != 4 || took != 3*maxExportRateLimitWait {
			t.Errorf("always limited: %+v after %d calls in %v, want a failed chapter after 4", got, calls, took)
		}
		if got, calls, took := run(t.Context(), "C", 99, maxExportRateLimitWait+time.Second); len(got.failed) != 1 || calls != 1 || took != 0 {
			t.Errorf("too long a wait: %+v after %d calls in %v, want it reported at once", got, calls, took)
		}
		ctx, cancel := context.WithCancel(t.Context())
		time.AfterFunc(5*time.Second, cancel)
		if got, _, took := run(ctx, "D", 99, time.Minute); !got.canceled || len(got.failed) != 0 || took != 5*time.Second {
			t.Errorf("cancelled while waiting: %+v after %v", got, took)
		}
	})
}

func TestExportSaysHowLongItWaitsForARateLimit(t *testing.T) {
	limits, calls := 1, 0
	p := limitedProvider{pageProvider{pagedProvider{name: "MangaDex"}, "http://127.0.0.1:1"}, &limits, time.Minute, &calls}
	m := NewAppModel("dev")
	m.chapter = NewChapterListModel("m1", "T", p)
	m.chapter.loading, m.chapter.chapters = false, []models.Chapter{{ID: "a", Number: "1"}, {ID: "b", Number: "2"}}
	m.state = stateReader // the wait keeps counting while another chapter is read
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	m.chapter.cancelExport = cancel
	send := func(msg tea.Msg) tea.Cmd {
		updated, cmd := m.Update(msg)
		m = updated.(AppModel)
		return cmd
	}

	// The real export says so before it starts to wait.
	msg := exportAllChaptersCmd(ctx, "m1", p, "T", m.chapter.chapters)().(batchExportMsg)
	if left := time.Until(msg.limitedUntil); left < 50*time.Second || left > time.Minute {
		t.Fatalf("first message = %+v, want the end of a one-minute wait", msg)
	}
	msg.next, msg.done = nil, 1
	if send(msg) == nil || m.chapter.flashMsg != "MangaDex giới hạn tốc độ, thử lại sau 60 giây (1/2)... [esc] Hủy" {
		t.Errorf("flash = %q", m.chapter.flashMsg)
	}
	msg.limitedUntil = time.Now().Add(-55 * time.Second).Add(time.Minute) // 5 seconds left
	m.chapter.limitedUntil = msg.limitedUntil
	if send(exportWaitTickMsg(msg.limitedUntil)) == nil || !strings.Contains(m.chapter.flashMsg, "sau 5 giây") {
		t.Errorf("later flash = %q, want 5 seconds left", m.chapter.flashMsg)
	}

	over := time.Now()
	m.chapter.limitedUntil = over
	send(exportWaitTickMsg(over))
	if m.chapter.flashMsg != "Đang xuất 1/2 chapters ra CBZ... [esc] Hủy" {
		t.Errorf("flash after the wait = %q, want the progress", m.chapter.flashMsg)
	}

	msg.limitedUntil = time.Now().Add(time.Minute)
	send(msg)
	m.state = stateChapters
	send(tea.KeyPressMsg{Code: tea.KeyEscape})
	send(exportWaitTickMsg(msg.limitedUntil))
	if ctx.Err() == nil || m.chapter.flashMsg != "Đang hủy xuất CBZ..." {
		t.Errorf("after esc: cancelled=%v flash=%q", ctx.Err() != nil, m.chapter.flashMsg)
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

func TestExportFlashNamesTheChapterOnce(t *testing.T) {
	m := NewChapterListModel("m", "T", nil)
	m.chapters = []models.Chapter{{ID: "c", Title: "Chương 12"}}
	next, _ := m.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	if flash := next.(ChapterListModel).flashMsg; !strings.Contains(flash, "Chương 12") || strings.Contains(flash, "Chapter Chương") {
		t.Errorf("flash = %q", flash)
	}
}
