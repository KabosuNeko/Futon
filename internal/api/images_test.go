package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// jpegMagic makes a test response look like an image.
const jpegMagic = "\xff\xd8\xff"

// testQQ returns a TruyenQQ provider pointed at base, without domain probing.
func testQQ(base string) *TruyenQQProvider {
	p := NewTruyenQQProvider()
	p.baseURL = base
	p.resolved = true
	return p
}

func TestFetchCoverUsesProviderReferer(t *testing.T) {
	cases := []struct {
		provider MangaProvider
		want     string
		ua       string
	}{
		{testQQ("https://qq.example"), "https://qq.example", browserUserAgent},
		{NewCuuTruyenProvider(), cuutruyenBaseURL + "/", browserUserAgent},
		// A browser UA gets MangaDex's bot challenge instead of the cover.
		{NewMangaDexProvider(), "https://mangadex.org", mangadexImageUserAgent},
		{NewBaoTangTruyenProvider(), baotangtruyenBaseURL, browserUserAgent},
	}
	for _, c := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if got := r.Header.Get("Referer"); got != c.want {
				t.Errorf("%s cover Referer = %q, want %q", c.provider.Name(), got, c.want)
			}
			if got := r.Header.Get("User-Agent"); got != c.ua {
				t.Errorf("%s cover UA = %q, want %q", c.provider.Name(), got, c.ua)
			}
			w.Write([]byte(jpegMagic + "cover"))
		}))
		data, err := FetchCover(context.Background(), c.provider, srv.URL)
		srv.Close()
		if err != nil || string(data) != jpegMagic+"cover" {
			t.Errorf("%s FetchCover = %q, %v", c.provider.Name(), data, err)
		}
	}
}

func TestImageClientHasTimeout(t *testing.T) {
	if imageClient.Timeout <= 0 {
		t.Fatal("image client has no timeout; a stalled CDN would hang a page or an export")
	}
	if imageClient.Timeout < 4*imageStallTimeout {
		t.Errorf("%v in all cuts off originals on a slow connection", imageClient.Timeout)
	}
}

func TestDownloadPageMangaDexHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != mangadexImageUserAgent {
			t.Errorf("User-Agent = %q, want %q", got, mangadexImageUserAgent)
		}
		if got := r.Header.Get("Referer"); got != "" {
			t.Errorf("MangaDex Referer = %q, want none", got)
		}
		w.Write([]byte(jpegMagic + "image-bytes"))
	}))
	defer srv.Close()

	data, err := DownloadPage(context.Background(), NewMangaDexProvider(), "chapter-uuid", srv.URL)
	if err != nil || string(data) != jpegMagic+"image-bytes" {
		t.Fatalf("DownloadPage = %q, %v", data, err)
	}
}

func TestDownloadPageUsesChapterReferer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Referer"); got != "https://qq.example/truyen-tranh/x-chap-1" {
			t.Errorf("Referer = %q", got)
		}
		if got := r.Header.Get("User-Agent"); got != defaultUserAgent {
			t.Errorf("User-Agent = %q, want %q", got, defaultUserAgent)
		}
		w.Write([]byte(jpegMagic + "image-bytes"))
	}))
	defer srv.Close()

	if _, err := DownloadPage(context.Background(), testQQ("https://qq.example"), "/truyen-tranh/x-chap-1", srv.URL); err != nil {
		t.Fatalf("DownloadPage error: %v", err)
	}
}

func TestDownloadPageWithoutProvider(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Referer") != "" {
			t.Errorf("unexpected Referer %q", r.Header.Get("Referer"))
		}
		w.Write([]byte(jpegMagic))
	}))
	defer srv.Close()
	if _, err := DownloadPage(context.Background(), nil, "c", srv.URL); err != nil {
		t.Fatal(err)
	}
}

func TestDownloadPageRetriesTransientErrors(t *testing.T) {
	old := imageRetryDelay
	imageRetryDelay = time.Millisecond
	defer func() { imageRetryDelay = old }()

	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts < 3 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		w.Write([]byte(jpegMagic + "image-bytes"))
	}))
	defer srv.Close()

	if _, err := DownloadPage(context.Background(), nil, "", srv.URL); err != nil {
		t.Fatalf("DownloadPage error after transient failures: %v", err)
	}
	if attempts != 3 {
		t.Errorf("attempts = %d, want 3", attempts)
	}
}

func TestDownloadPageDoesNotRetryClientErrors(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()

	if _, err := DownloadPage(context.Background(), nil, "", srv.URL); err == nil {
		t.Fatal("expected an error")
	}
	if attempts != 1 {
		t.Errorf("attempts = %d, want 1 (403 is not transient)", attempts)
	}
}

func TestDownloadChapterPagesFailsOnAnyMissingPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/2" {
			http.Error(w, "gone", http.StatusNotFound)
			return
		}
		w.Write([]byte(jpegMagic))
	}))
	defer srv.Close()

	urls := []string{srv.URL + "/1", srv.URL + "/2", srv.URL + "/3"}
	_, err := DownloadChapterPages(context.Background(), nil, "", urls)
	if err == nil || !strings.Contains(err.Error(), "trang 2/3") {
		t.Fatalf("err = %v, want it to name page 2/3", err)
	}
}

func TestDownloadChapterPagesKeepsOrder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(jpegMagic + r.URL.Path))
	}))
	defer srv.Close()

	var urls []string
	for i := 0; i < 10; i++ {
		urls = append(urls, fmt.Sprintf("%s/p%d", srv.URL, i))
	}
	images, err := DownloadChapterPages(context.Background(), nil, "", urls)
	if err != nil {
		t.Fatal(err)
	}
	for i, img := range images {
		if want := fmt.Sprintf(jpegMagic+"/p%d", i); string(img) != want {
			t.Errorf("images[%d] = %q, want %q", i, img, want)
		}
	}
}

func TestDownloadChapterPagesRejectsEmptyList(t *testing.T) {
	if _, err := DownloadChapterPages(context.Background(), nil, "", nil); err == nil {
		t.Fatal("expected an error for a chapter without pages")
	}
}

func TestDownloadPageRejectsOversizedImage(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write(make([]byte, maxImageBytes+1))
	}))
	defer srv.Close()

	if _, err := DownloadPage(context.Background(), nil, "", srv.URL); err == nil || !strings.Contains(err.Error(), "quá lớn") {
		t.Fatalf("err = %v, want an oversized-image error", err)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("requests = %d, want 1 (too large is not transient)", n)
	}
}

func TestLookupCoverOnEverySource(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/manga/md-1":
			fmt.Fprint(w, `{"data":{"id":"md-1","relationships":[{"type":"cover_art","attributes":{"fileName":"c.jpg"}}]}}`)
		case "/truyen-tranh/qq-1", "/truyen/ct-1":
			fmt.Fprint(w, `<meta property="og:image" content="https://cdn.example/og.jpg">`)
		case "/truyen-tranh/bt-1":
			fmt.Fprint(w, `<meta property="og:image" content="https://bt.example/logo.png">
				<div class="col-image"><img src="https://bt.example/cover.jpg"></div>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldMD, oldCT := mangadexBaseURL, cuutruyenBaseURL
	mangadexBaseURL, cuutruyenBaseURL = srv.URL, srv.URL
	defer func() { mangadexBaseURL, cuutruyenBaseURL = oldMD, oldCT }()
	bt := NewBaoTangTruyenProvider()
	bt.baseURL = srv.URL

	cases := []struct {
		p    MangaProvider
		id   string
		want string
	}{
		{NewMangaDexProvider(), "md-1", "https://uploads.mangadex.org/covers/md-1/c.jpg.256.jpg"},
		{testQQ(srv.URL), "/truyen-tranh/qq-1", "https://cdn.example/og.jpg"},
		{bt, "/truyen-tranh/bt-1", "https://bt.example/cover.jpg"}, // not the og:image logo
		{NewCuuTruyenProvider(), "/truyen/ct-1", "https://cdn.example/og.jpg"},
	}
	for _, c := range cases {
		if got, err := LookupCover(context.Background(), c.p, c.id); err != nil || got != c.want {
			t.Errorf("%s: cover = %q, %v; want %q", c.p.Name(), got, err, c.want)
		}
	}
	if _, err := LookupCover(context.Background(), testQQ(srv.URL), "/truyen-tranh/missing"); err == nil {
		t.Error("a missing page must be an error, not an empty cover")
	}
}

func TestBaoTangCoverNeverFallsBackToTheLogo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<meta property="og:image" content="https://bt.example/logo.png"><div class="new-layout"></div>`)
	}))
	defer srv.Close()
	bt := NewBaoTangTruyenProvider()
	bt.baseURL = srv.URL
	if got, err := LookupCover(context.Background(), bt, "/truyen-tranh/x"); err == nil {
		t.Errorf("cover = %q, want an error instead of the og:image logo", got)
	}
}

func TestDownloadChapterPagesRejectsHTML(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/2" {
			fmt.Fprint(w, "<html><body>Just a moment...</body></html>")
			return
		}
		w.Write([]byte(jpegMagic))
	}))
	defer srv.Close()

	_, err := DownloadChapterPages(context.Background(), nil, "", []string{srv.URL + "/1", srv.URL + "/2"})
	if err == nil || !strings.Contains(err.Error(), "trang 2/2") {
		t.Fatalf("err = %v, want it to name page 2/2", err)
	}
}

func TestSlowImageIsNotCutOff(t *testing.T) {
	oldStall, oldDelay := imageStallTimeout, imageRetryDelay
	imageStallTimeout, imageRetryDelay = 300*time.Millisecond, time.Millisecond
	defer func() { imageStallTimeout, imageRetryDelay = oldStall, oldDelay }()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(jpegMagic))
		for range 8 {
			w.(http.Flusher).Flush()
			if r.URL.Path == "/stalled" {
				<-r.Context().Done()
				return
			}
			time.Sleep(60 * time.Millisecond)
			w.Write([]byte("x"))
		}
	}))
	defer srv.Close()

	// 480ms in all, but never 300ms without data.
	data, err := DownloadPage(context.Background(), nil, "c", srv.URL+"/slow")
	if err != nil || string(data) != jpegMagic+"xxxxxxxx" {
		t.Errorf("slow image = %q, %v", data, err)
	}
	if _, err := DownloadPage(context.Background(), nil, "c", srv.URL+"/stalled"); err == nil || strings.Contains(err.Error(), "canceled") {
		t.Errorf("stalled image: err = %v, want a timeout", err)
	}
}

func TestRateLimitErrorsCarryTheWait(t *testing.T) {
	wait, requests := "0", 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.Header().Set("Retry-After", wait)
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	var limited *RateLimitError

	// Limited again right after the one wait: the caller may wait once more.
	if _, err := httpGet(context.Background(), http.DefaultClient, srv.URL, "test"); !errors.As(err, &limited) {
		t.Errorf("httpGet = %v, want a RateLimitError", err)
	}

	wait, requests = "45", 0
	_, err := DownloadChapterPages(context.Background(), nil, "c", []string{srv.URL})
	if !errors.As(err, &limited) || limited.Wait != 45*time.Second || requests != 1 {
		t.Errorf("page = %v after %d requests, want the 45s wait reported after one", err, requests)
	}
}

func TestPageWaitsAsLongAsTheServerAsks(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests++; requests == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Write([]byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01"))
	}))
	defer srv.Close()
	start := time.Now()
	if _, err := DownloadPage(context.Background(), nil, "c", srv.URL); err != nil || time.Since(start) < time.Second {
		t.Errorf("err = %v after %v, want the page after the 1s wait", err, time.Since(start))
	}
}

func TestShortRateLimitWaitsAreAnnounced(t *testing.T) {
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if requests++; requests%2 == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Write([]byte(jpegMagic))
	}))
	defer srv.Close()
	var waits []time.Duration
	ctx := WithRateLimitNotice(context.Background(), func(d time.Duration) { waits = append(waits, d) })
	if resp, err := httpGet(ctx, http.DefaultClient, srv.URL, "test"); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}
	if _, err := DownloadPage(ctx, nil, "c", srv.URL); err != nil {
		t.Fatal(err)
	}
	if len(waits) != 2 || waits[0] != time.Second || waits[1] != time.Second {
		t.Errorf("announced waits = %v, want one second for the request and for the image", waits)
	}
}
