package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMangaDexReaderUsesReducedImagesAndExportsOriginals(t *testing.T) {
	saver := `,"dataSaver":["1.jpg","2.jpg"]`
	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"baseUrl":"https://n.example","chapter":{"hash":"h","data":["1.png","2.png"]%s}}`, saver)
	})
	p, ctx := NewMangaDexProvider(), context.Background()
	if got, err := ReaderPages(ctx, p, "c"); err != nil || strings.Join(got, " ") != "https://n.example/data-saver/h/1.jpg https://n.example/data-saver/h/2.jpg" {
		t.Errorf("reader pages = %v, %v", got, err)
	}
	if got, err := p.FetchPages(ctx, "c"); err != nil || strings.Join(got, " ") != "https://n.example/data/h/1.png https://n.example/data/h/2.png" {
		t.Errorf("export pages = %v, %v", got, err)
	}
	saver = "" // a chapter without reduced images is still readable
	if got, err := ReaderPages(ctx, p, "c"); err != nil || len(got) != 2 || !strings.Contains(got[0], "/data/") {
		t.Errorf("fallback pages = %v, %v", got, err)
	}
}

func TestExpiredLinksAreFetchedAgainOnce(t *testing.T) {
	var lists atomic.Int32
	var srvURL string
	working := true
	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/at-home/"):
			lists.Add(1)
			fmt.Fprintf(w, `{"baseUrl":"%s/new","chapter":{"hash":"h","data":["1","2"],"dataSaver":["1","2"]}}`, srvURL)
		case strings.HasPrefix(r.URL.Path, "/new/") && working:
			w.Write([]byte(jpegMagic))
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	})
	srvURL = mangadexBaseURL
	old := []string{srvURL + "/old/1", srvURL + "/old/2"}

	data, fresh, err := DownloadReaderPage(context.Background(), NewMangaDexProvider(), "c", old, 1)
	if err != nil || len(data) == 0 || len(fresh) != 2 || !strings.HasSuffix(fresh[1], "/new/data-saver/h/2") {
		t.Fatalf("data=%d bytes, fresh=%v, err=%v; want page 2 from the new links", len(data), fresh, err)
	}
	working = false
	lists.Store(0)
	if _, _, err := DownloadReaderPage(context.Background(), NewMangaDexProvider(), "c", old, 1); err == nil || lists.Load() != 1 {
		t.Errorf("err = %v after %d lists, want an error after one", err, lists.Load())
	}
	// Links of the other sources do not expire: no extra request.
	lists.Store(0)
	if _, fresh, err := DownloadReaderPage(context.Background(), testQQ(srvURL), "c", old, 1); err == nil || fresh != nil || lists.Load() != 0 {
		t.Errorf("TruyenQQ: fresh=%v err=%v lists=%d", fresh, err, lists.Load())
	}
}

func TestMangaDexAtHomeDownloadsAreReported(t *testing.T) {
	reports := make(chan map[string]any, 4)
	report := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.Method != http.MethodPost {
			t.Errorf("report: %s %v", r.Method, err)
		}
		reports <- body
	}))
	defer report.Close()
	node := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/bad" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("X-Cache", "HIT, MISS")
		w.Write([]byte(jpegMagic + "12345"))
	}))
	defer node.Close()
	oldURL, oldClient := mangadexReportURL, imageClient
	mangadexReportURL, imageClient = report.URL, node.Client()
	defer func() { mangadexReportURL, imageClient = oldURL, oldClient }()

	p := NewMangaDexProvider()
	next := func() map[string]any {
		t.Helper()
		select {
		case r := <-reports:
			return r
		case <-time.After(5 * time.Second):
			t.Fatal("no report")
			return nil
		}
	}
	if _, err := DownloadPage(context.Background(), p, "c", node.URL+"/ok"); err != nil {
		t.Fatal(err)
	}
	if r := next(); r["success"] != true || r["cached"] != true || r["bytes"] != 8.0 || r["url"] != node.URL+"/ok" {
		t.Errorf("report = %v", r)
	}
	if _, err := DownloadPage(context.Background(), p, "c", node.URL+"/bad"); err == nil {
		t.Fatal("expected an error")
	}
	if r := next(); r["success"] != false || r["cached"] != false {
		t.Errorf("failure report = %v", r)
	}
	p.reportImage("https://uploads.mangadex.org/data/x.jpg", imageResult{}, 0)
	select {
	case r := <-reports:
		t.Errorf("an image from mangadex.org was reported: %v", r)
	case <-time.After(100 * time.Millisecond):
	}
}

// BenchmarkMangaDexPages downloads the first 8 pages of a new chapter in both
// qualities. It needs the network:
//
//	FUTON_LIVE_BENCH=1 go test ./internal/api -run '^$' -bench MangaDexPages -benchtime 1x
func BenchmarkMangaDexPages(b *testing.B) {
	if os.Getenv("FUTON_LIVE_BENCH") == "" {
		b.Skip("set FUTON_LIVE_BENCH=1 to download from MangaDex")
	}
	p, ctx := NewMangaDexProvider(), context.Background()
	mangas, err := p.FetchLatest(ctx, 1)
	if err != nil {
		b.Fatal(err)
	}
	var chapterID string
	for _, manga := range mangas {
		chapters, _ := p.FetchChapters(ctx, manga.ID)
		if len(chapters) == 0 {
			continue
		}
		id := chapters[len(chapters)-1].ID
		if urls, _ := p.FetchPages(ctx, id); len(urls) >= 8 {
			chapterID = id
			break
		}
	}
	for name, list := range map[string]func(context.Context, string) ([]string, error){"original": p.FetchPages, "reader": p.readerPages} {
		b.Run(name, func(b *testing.B) {
			for b.Loop() {
				urls, err := list(ctx, chapterID)
				if err != nil {
					b.Fatal(err)
				}
				images, err := DownloadChapterPages(ctx, p, chapterID, urls[:8])
				if err != nil {
					b.Fatal(err)
				}
				total := 0
				for _, img := range images {
					total += len(img)
				}
				b.ReportMetric(float64(total)/1024/8, "KB/page")
			}
		})
	}
}
