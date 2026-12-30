package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/PuerkitoBio/goquery"
)

const defaultUserAgent = "Futon-App/1.0"

// browserUserAgent is sent to the HTML providers and image CDNs that reject
// non-browser clients.
const browserUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/127.0.0.0 Safari/537.36"

const providerTimeout = 10 * time.Second
const providerMaxRetries = 2

// Values of FilterOptions.Status, in the order the filter screen offers them.
const (
	StatusAll = iota
	StatusOngoing
	StatusCompleted
)

// Values of FilterOptions.Sort, in the order the filter screen offers them.
const (
	SortUpdated = iota
	SortPopular
	SortRating
	SortAlphabetical
)

type FilterOptions struct {
	Status int // one of the Status constants
	Sort   int // one of the Sort constants
	Genre  int // index into FilterGenres; 0 means all genres
	Page   int
}

// FilterGenres lists the genres the filter screen offers. Index 0 is "all";
// every provider keeps a slug table with exactly this length and order.
var FilterGenres = []string{"Tất cả", "Action", "Adventure", "Comedy", "Drama", "Fantasy", "Isekai", "Romance", "Shounen", "Webtoons / Manhwa"}

// genreSlug returns the provider slug for opts.Genre, or "" for "all".
func genreSlug(slugs []string, genre int) (string, error) {
	if genre <= 0 {
		return "", nil
	}
	if genre >= len(slugs) || slugs[genre] == "" {
		return "", fmt.Errorf("thể loại không hỗ trợ: %d", genre)
	}
	return slugs[genre], nil
}

// MangaProvider is implemented by every manga source. The context cancels a
// request that the UI no longer needs (e.g. a superseded search).
type MangaProvider interface {
	Name() string
	Search(ctx context.Context, keyword string) ([]models.Manga, error)
	FetchLatest(ctx context.Context, page int) ([]models.Manga, error)
	Filter(ctx context.Context, opts FilterOptions) ([]models.Manga, error)
	FetchChapters(ctx context.Context, mangaID string) ([]models.Chapter, error)
	FetchPages(ctx context.Context, chapterID string) ([]string, error)
}

// errEmptyList reports a list page that parsed to nothing. A latest-updates
// page is never legitimately empty, so this means the markup changed.
var errEmptyList = fmt.Errorf("không đọc được danh sách truyện (trang có thể đã đổi giao diện)")

// firstPage passes a list page on, reporting an empty first page as
// errEmptyList: a later page may end the list, the first one never is empty.
func firstPage(mangas []models.Manga, err error, page int) ([]models.Manga, error) {
	if err == nil && len(mangas) == 0 && page == 1 {
		return nil, errEmptyList
	}
	return mangas, err
}

func resolveURL(baseURL, path string) string {
	if strings.HasPrefix(path, "http") {
		return path
	}
	return strings.TrimRight(baseURL, "/") + "/" + strings.TrimPrefix(path, "/")
}

// getDoc fetches an HTML page as a browser would and parses it.
func getDoc(ctx context.Context, client *http.Client, endpoint string) (*goquery.Document, error) {
	resp, err := httpGet(ctx, client, endpoint, browserUserAgent)
	if err != nil {
		return nil, err
	}
	return parseDoc(resp)
}

// parseDoc parses and closes an HTML response.
func parseDoc(resp *http.Response) (*goquery.Document, error) {
	defer resp.Body.Close()
	doc, err := goquery.NewDocumentFromReader(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("parse HTML: %w", err)
	}
	return doc, nil
}

// pageCover reads a manga's cover from its page: the image matching
// selector, or the page's og:image when there is none. A source with a
// selector gets no og:image fallback: it may be the site logo.
func pageCover(doc *goquery.Document, selector string) string {
	if selector != "" {
		src, _ := imageSrc(doc.Find(selector).First())
		return src
	}
	cover, _ := doc.Find(`meta[property="og:image"]`).Attr("content")
	return strings.TrimSpace(cover)
}

// imageSrc reads an image URL, preferring the attributes lazy-loading sites
// keep the real URL in over src.
func imageSrc(s *goquery.Selection) (string, bool) {
	for _, attr := range []string{"data-original", "data-src", "data-lazy-src"} {
		if v, exists := s.Attr(attr); exists && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), true
		}
	}
	src, exists := s.Attr("src")
	if exists && strings.TrimSpace(src) != "" {
		return strings.TrimSpace(src), true
	}
	return "", false
}

// imageSrcs returns the URL of every image in s that has one.
func imageSrcs(s *goquery.Selection) []string {
	var urls []string
	s.Each(func(_ int, img *goquery.Selection) {
		if src, ok := imageSrc(img); ok {
			urls = append(urls, src)
		}
	})
	return urls
}
