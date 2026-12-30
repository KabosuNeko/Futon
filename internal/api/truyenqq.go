package api

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/KabosuNeko/Futon/internal/models"
	"github.com/PuerkitoBio/goquery"
)

const (
	truyenqqPrimaryURL = "https://truyenqqko.com"
	// truyenqqFallbackURL is TruyenGG, a mirror serving the same catalog
	// under the same paths.
	truyenqqFallbackURL = "https://truyenggvn.com"
)

func NewTruyenQQProvider() *TruyenQQProvider {
	return newTruyenQQProvider(truyenqqPrimaryURL, truyenqqFallbackURL)
}

// truyenqqGenres are genre slugs in FilterGenres order (checked against the
// site menus of TruyenQQ and its TruyenGG mirror, which share them).
var truyenqqGenres = []string{"", "action-26", "adventure-27", "comedy-28", "drama-29", "fantasy-30", "isekai-85", "romance-36", "shounen-31", "manhwa-49"}

// TruyenQQProvider scrapes TruyenQQ, or its mirror when the site is down.
type TruyenQQProvider struct {
	fallbacks  []string
	httpClient *http.Client

	mu       sync.Mutex // guards the fields below
	baseURL  string
	resolved bool
	probedAt time.Time
}

func newTruyenQQProvider(baseURL string, fallbacks ...string) *TruyenQQProvider {
	return &TruyenQQProvider{
		baseURL:    baseURL,
		fallbacks:  fallbacks,
		httpClient: &http.Client{Timeout: providerTimeout},
	}
}

// base returns the mirror in use, picking a reachable one on first use, so
// that starting the app does not wait for the network. While none answers
// (offline) the primary is used and the mirrors are probed again later.
func (p *TruyenQQProvider) base() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.resolved || time.Since(p.probedAt) < probeRetryDelay {
		return p.baseURL
	}
	for _, domain := range append([]string{p.baseURL}, p.fallbacks...) {
		if p.tryDomain(domain) {
			p.baseURL, p.resolved = domain, true
			break
		}
	}
	p.probedAt = time.Now()
	return p.baseURL
}

// probeRetryDelay keeps the requests of one screen from each waiting for the
// same failing probes.
const probeRetryDelay = 30 * time.Second

// probeTimeout bounds each mirror probe, so being offline does not stall the
// first TruyenQQ request for long. The probe deliberately ignores the caller's
// context: a cancelled search must not settle the mirror choice.
const probeTimeout = 3 * time.Second

func (p *TruyenQQProvider) tryDomain(domain string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, domain, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", browserUserAgent)
	resp, err := p.httpClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func (p *TruyenQQProvider) Name() string {
	return "TruyenQQ"
}

func (p *TruyenQQProvider) Search(ctx context.Context, keyword string) ([]models.Manga, error) {
	endpoint := resolveURL(p.base(), "/frontend/search/search")

	form := url.Values{
		"search": {keyword},
		"type":   {"0"},
	}

	resp, err := httpDo(ctx, p.httpClient, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return nil, fmt.Errorf("tạo request: %w", err)
		}
		req.Header.Set("User-Agent", browserUserAgent)
		// The HTML search endpoint requires these exact headers to return HTML.
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("Referer", p.base())
		return req, nil
	})
	if err != nil {
		return nil, err
	}
	doc, err := parseDoc(resp)
	if err != nil {
		return nil, err
	}

	mangas := make([]models.Manga, 0)
	doc.Find("li").Each(func(i int, s *goquery.Selection) {
		if s.HasClass("no_result") {
			return
		}
		a := s.Find("a")
		href, exists := a.Attr("href")
		if !exists || href == "" {
			return
		}
		name := strings.TrimSpace(s.Find(".search_info .name").Text())
		if name == "" {
			return
		}
		cover, _ := s.Find(".search_avatar img").Attr("src")
		mangas = append(mangas, models.Manga{
			ID:       TruyenQQPath(href),
			Title:    name,
			CoverURL: cover,
		})
	})

	return mangas, nil
}

func parseTruyenQQList(doc *goquery.Document) []models.Manga {
	mangas := make([]models.Manga, 0)
	doc.Find(".list_grid li, .list-stories li, .story-item").Each(func(i int, s *goquery.Selection) {
		a := s.Find("h3 a, .book_name a, .title a, a.qtip").First()
		if a.Length() == 0 {
			a = s.Find("a").First()
		}
		href, exists := a.Attr("href")
		if !exists || href == "" {
			return
		}
		name := strings.TrimSpace(a.Text())
		if name == "" {
			name = strings.TrimSpace(s.Find(".book_info h3").Text())
		}
		if name == "" {
			return
		}
		cover, _ := imageSrc(s.Find("img"))
		mangas = append(mangas, models.Manga{
			ID:       TruyenQQPath(href),
			Title:    name,
			CoverURL: cover,
		})
	})
	return mangas
}

// TruyenQQPath reduces a manga/chapter link to its path without ".html".
// IDs stay valid on every mirror, and the same manga gets the same ID whether
// it came from search (absolute links) or a list page (relative links).
// Also used to migrate entries saved as absolute URLs of either mirror.
func TruyenQQPath(href string) string {
	href = strings.TrimSpace(href)
	if u, err := url.Parse(href); err == nil && u.Host != "" {
		href = u.Path
	}
	return strings.TrimSuffix(href, ".html")
}

func (p *TruyenQQProvider) coverReferer() string {
	return p.base()
}

// pageReferer resolves a chapter path against the mirror currently in use.
func (p *TruyenQQProvider) pageReferer(chapterID string) string {
	return resolveURL(p.base(), chapterID)
}

// listURL builds a paginated list URL: /path[/trang-N][?query]. Both mirrors
// accept paths without ".html" (TruyenQQ even drops the query when
// redirecting a ".html" path).
func (p *TruyenQQProvider) listURL(path string, page int, query url.Values) string {
	u := path
	if page > 1 {
		u += fmt.Sprintf("/trang-%d", page)
	}
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return resolveURL(p.base(), u)
}

func (p *TruyenQQProvider) fetchList(ctx context.Context, endpoint string) ([]models.Manga, error) {
	resp, err := httpDo(ctx, p.httpClient, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("tạo request: %w", err)
		}
		req.Header.Set("User-Agent", browserUserAgent)
		req.Header.Set("Referer", p.base())
		return req, nil
	})
	if err != nil {
		return nil, err
	}
	doc, err := parseDoc(resp)
	if err != nil {
		return nil, err
	}
	return parseTruyenQQList(doc), nil
}

func (p *TruyenQQProvider) FetchLatest(ctx context.Context, page int) ([]models.Manga, error) {
	page = max(1, page)
	mangas, err := p.fetchList(ctx, p.listURL("/truyen-moi-cap-nhat", page, nil))
	return firstPage(mangas, err, page)
}

// Filter uses the genre page when a genre is chosen, since it accepts status
// and sort parameters. Without a genre the sites only offer fixed lists, so
// status wins over sort, and unsupported combinations show the latest list.
func (p *TruyenQQProvider) Filter(ctx context.Context, opts FilterOptions) ([]models.Manga, error) {
	page := max(1, opts.Page)
	genre, err := genreSlug(truyenqqGenres, opts.Genre)
	if err != nil {
		return nil, err
	}

	var endpoint string
	switch {
	case genre != "":
		q := url.Values{}
		switch opts.Status {
		case StatusOngoing:
			q.Set("status", "0")
		case StatusCompleted:
			q.Set("status", "2")
		}
		switch opts.Sort {
		case SortPopular, SortRating:
			q.Set("sort", "4") // most viewed
		default:
			q.Set("sort", "2") // recently updated
		}
		endpoint = p.listURL("/the-loai/"+genre, page, q)
	case opts.Status == StatusCompleted:
		endpoint = p.listURL("/truyen-hoan-thanh", page, nil)
	case opts.Sort == SortPopular:
		endpoint = p.listURL("/top-thang", page, nil)
	case opts.Sort == SortRating:
		endpoint = p.listURL("/truyen-yeu-thich", page, nil)
	default:
		return p.FetchLatest(ctx, page)
	}
	return p.fetchList(ctx, endpoint)
}

func (p *TruyenQQProvider) FetchChapters(ctx context.Context, mangaURL string) ([]models.Chapter, error) {
	doc, err := getDoc(ctx, p.httpClient, resolveURL(p.base(), mangaURL))
	if err != nil {
		return nil, err
	}

	chapters := make([]models.Chapter, 0)
	doc.Find(".works-chapter-list .works-chapter-item a").Each(func(i int, s *goquery.Selection) {
		href, exists := s.Attr("href")
		title := strings.TrimSpace(s.Text())
		if !exists || title == "" {
			return
		}
		chapters = append(chapters, models.Chapter{
			ID:    TruyenQQPath(href),
			Title: title,
		})
	})

	slices.Reverse(chapters)
	return chapters, nil
}

func (p *TruyenQQProvider) lookupCover(ctx context.Context, mangaID string) (string, error) {
	doc, err := getDoc(ctx, p.httpClient, resolveURL(p.base(), mangaID))
	if err != nil {
		return "", err
	}
	return pageCover(doc, ""), nil
}

// truyenqqBannerPath marks the site's own banner, sometimes put before the
// first page of a chapter.
const truyenqqBannerPath = "/template/frontend/images/banner/"

func (p *TruyenQQProvider) FetchPages(ctx context.Context, chapterID string) ([]string, error) {
	doc, err := getDoc(ctx, p.httpClient, resolveURL(p.base(), chapterID))
	if err != nil {
		return nil, err
	}

	return slices.DeleteFunc(imageSrcs(doc.Find(".page-chapter img")), func(src string) bool {
		return strings.Contains(src, truyenqqBannerPath)
	}), nil
}
