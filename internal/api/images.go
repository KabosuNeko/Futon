package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Providers describe the headers their image CDNs expect by implementing any
// of these optional interfaces; the image functions below apply them.
type (
	// coverReferrer names the Referer for cover images.
	coverReferrer interface{ coverReferer() string }
	// pageReferrer names the Referer for a chapter's page images, typically
	// the chapter's absolute URL (chapter IDs may be paths).
	pageReferrer interface {
		pageReferer(chapterID string) string
	}
	// imageAgent overrides the User-Agent for page images.
	imageAgent interface{ imageUserAgent() string }
	// coverLooker finds a manga's cover URL from its ID, for entries saved
	// without one.
	coverLooker interface {
		lookupCover(ctx context.Context, mangaID string) (string, error)
	}
	// readerPager lists smaller versions of a chapter's pages for reading on
	// screen; FetchPages lists the originals. Its links may expire.
	readerPager interface {
		readerPages(ctx context.Context, chapterID string) ([]string, error)
	}
	// imageReporter is told how each page download went.
	imageReporter interface {
		reportImage(imageURL string, res imageResult, took time.Duration)
	}
)

// imageClient bounds image downloads; a stalled CDN must not hang a reader
// page or an export. The limit is long because originals of a few MB arrive
// slowly, four at a time; imageStallTimeout ends dead connections sooner.
var imageClient = &http.Client{Timeout: 2 * time.Minute}

// imageStallTimeout is how long an image download may go without data.
var imageStallTimeout = 15 * time.Second

var errImageStalled = errors.New("máy chủ ảnh ngừng phản hồi")

// stallReader restarts timer whenever data arrives.
type stallReader struct {
	r     io.Reader
	timer *time.Timer
}

func (s stallReader) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	if n > 0 {
		s.timer.Reset(imageStallTimeout)
	}
	return n, err
}

// imageMaxAttempts covers the transient CDN failures (resets, 5xx, 429) that
// otherwise turn one flaky page into a failed chapter.
const imageMaxAttempts = 3

// imageRetryDelay is the base backoff between attempts; tests shorten it.
var imageRetryDelay = 500 * time.Millisecond

// maxImageBytes caps one downloaded image; real pages are a few MB at most.
const maxImageBytes = 32 << 20

// MaxConcurrentPageDownloads bounds parallel page downloads for one chapter,
// in exports and in the reader.
const MaxConcurrentPageDownloads = 4

// FetchCover downloads a cover image with the provider's cover headers.
func FetchCover(ctx context.Context, p MangaProvider, coverURL string) ([]byte, error) {
	if coverURL == "" {
		return nil, fmt.Errorf("cover URL trống")
	}
	referer := ""
	if r, ok := p.(coverReferrer); ok {
		referer = r.coverReferer()
	}
	// MangaDex answers browser UAs with a bot challenge page, not the image.
	userAgent := browserUserAgent
	if a, ok := p.(imageAgent); ok {
		userAgent = a.imageUserAgent()
	}
	res, _, err := fetchImage(ctx, coverURL, userAgent, referer)
	return res.data, err
}

// LookupCover finds the cover URL of mangaID on its source.
func LookupCover(ctx context.Context, p MangaProvider, mangaID string) (string, error) {
	l, ok := p.(coverLooker)
	if !ok {
		return "", fmt.Errorf("nguồn không hỗ trợ tìm ảnh bìa")
	}
	cover, err := l.lookupCover(ctx, mangaID)
	if err == nil && cover == "" {
		err = fmt.Errorf("không tìm thấy ảnh bìa")
	}
	return cover, err
}

// ReaderPages lists the page images to show in the reader.
func ReaderPages(ctx context.Context, p MangaProvider, chapterID string) ([]string, error) {
	if r, ok := p.(readerPager); ok {
		return r.readerPages(ctx, chapterID)
	}
	return p.FetchPages(ctx, chapterID)
}

// HasReducedPages reports whether ReaderPages lists smaller images than
// FetchPages, so reader pages must not be saved in place of the originals.
func HasReducedPages(p MangaProvider) bool {
	_, ok := p.(readerPager)
	return ok
}

// DownloadReaderPage downloads page index of urls (from ReaderPages). When a
// source whose links expire fails, it asks for the links again and tries once
// more; fresh is then the new list, for the pages still to come.
func DownloadReaderPage(ctx context.Context, p MangaProvider, chapterID string, urls []string, index int) (data []byte, fresh []string, err error) {
	data, err = DownloadPage(ctx, p, chapterID, urls[index])
	if err == nil || ctx.Err() != nil || !HasReducedPages(p) {
		return data, nil, err
	}
	fresh, listErr := ReaderPages(ctx, p, chapterID)
	if listErr != nil || len(fresh) != len(urls) {
		return nil, nil, err
	}
	data, err = DownloadPage(ctx, p, chapterID, fresh[index])
	return data, fresh, err
}

// DownloadPage fetches one page image of chapterID with the headers the
// provider's CDN expects, retrying transient failures. p may be nil.
func DownloadPage(ctx context.Context, p MangaProvider, chapterID, imageURL string) ([]byte, error) {
	userAgent := defaultUserAgent
	if a, ok := p.(imageAgent); ok {
		userAgent = a.imageUserAgent()
	}
	referer := ""
	if r, ok := p.(pageReferrer); ok {
		referer = r.pageReferer(chapterID)
	}

	var lastErr error
	var limited *RateLimitError
	for attempt := 0; attempt < imageMaxAttempts; attempt++ {
		if attempt > 0 {
			delay, sleep := time.Duration(attempt)*imageRetryDelay, sleepCtx
			if errors.As(lastErr, &limited) {
				delay, sleep = max(delay, limited.Wait), WaitRateLimit
			}
			if err := sleep(ctx, delay); err != nil {
				return nil, err
			}
		}
		start := time.Now()
		res, retry, err := fetchImage(ctx, imageURL, userAgent, referer)
		if r, ok := p.(imageReporter); ok && ctx.Err() == nil {
			r.reportImage(imageURL, res, time.Since(start))
		}
		if err == nil {
			return res.data, nil
		}
		if !retry || ctx.Err() != nil || errors.As(err, &limited) && limited.Wait > maxRateLimitWait {
			return nil, err
		}
		lastErr = err
	}
	return nil, lastErr
}

// imageResult is the outcome of one image request; data is nil on failure.
type imageResult struct {
	data   []byte
	bytes  int  // body bytes received, also on failure
	cached bool // the server had it cached (X-Cache: HIT)
}

// fetchImage performs one image request. retry reports whether the failure
// is transient.
func fetchImage(ctx context.Context, rawURL, userAgent, referer string) (res imageResult, retry bool, err error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	timer := time.AfterFunc(imageStallTimeout, func() { cancel(errImageStalled) })
	defer timer.Stop()
	defer func() {
		if err != nil && context.Cause(ctx) == errImageStalled {
			err = errImageStalled
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return res, false, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "image/webp,image/png,image/jpeg,image/gif,*/*;q=0.8")
	if referer != "" {
		req.Header.Set("Referer", referer)
	}

	resp, err := imageClient.Do(req)
	if err != nil {
		return res, true, fmt.Errorf("tải ảnh: %w", unwrapURLError(err))
	}
	defer resp.Body.Close()
	res.cached = strings.HasPrefix(resp.Header.Get("X-Cache"), "HIT")
	if resp.StatusCode == http.StatusTooManyRequests {
		return res, true, &RateLimitError{Wait: rateLimitWait(resp.Header, time.Now())}
	}
	if resp.StatusCode != http.StatusOK {
		return res, resp.StatusCode >= 500, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	// One byte past the cap tells an oversized image from one exactly at it.
	data, err := io.ReadAll(io.LimitReader(stallReader{resp.Body, timer}, maxImageBytes+1))
	res.bytes = len(data)
	if err != nil {
		return res, true, err
	}
	if len(data) > maxImageBytes {
		return res, false, fmt.Errorf("ảnh quá lớn (> %d MB)", maxImageBytes>>20)
	}
	if len(data) == 0 {
		return res, true, fmt.Errorf("ảnh rỗng")
	}
	// Bot checks and CDN error pages can answer 200 with HTML or JSON.
	if strings.HasPrefix(http.DetectContentType(data), "text/") {
		return res, false, fmt.Errorf("máy chủ không trả về ảnh")
	}
	res.data = data
	return res, false, nil
}

// DownloadChapterPages downloads every page of a chapter a few at a time,
// preserving order. It fails if any page cannot be downloaded, naming it.
func DownloadChapterPages(ctx context.Context, p MangaProvider, chapterID string, urls []string) ([][]byte, error) {
	if len(urls) == 0 {
		return nil, fmt.Errorf("danh sách URL ảnh trống")
	}
	pageCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	var (
		images   = make([][]byte, len(urls))
		sem      = make(chan struct{}, MaxConcurrentPageDownloads)
		wg       sync.WaitGroup
		failOnce sync.Once
		firstErr error
	)
	for i, u := range urls {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-pageCtx.Done():
				return
			}
			data, err := DownloadPage(pageCtx, p, chapterID, u)
			if err != nil {
				// The chapter fails anyway; record the first cause and stop the rest.
				failOnce.Do(func() {
					firstErr = fmt.Errorf("tải trang %d/%d: %w", i+1, len(urls), err)
					cancel()
				})
				return
			}
			images[i] = data
		}(i, u)
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return images, nil
}
