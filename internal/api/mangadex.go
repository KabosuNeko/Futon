package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/KabosuNeko/Futon/internal/models"
)

type MangaDexProvider struct {
	mu         sync.RWMutex
	lang       string
	httpClient *http.Client
}

// mangadexBaseURL is overridable in tests (see mangadex_test.go).
var mangadexBaseURL = "https://api.mangadex.org"

// mangadexSearchPageLimit is the number of results fetched per search request
// (the API maximum).
const mangadexSearchPageLimit = 100

// mangadexSearchMaxPages caps search pagination. A broad query ("the") can
// match thousands of titles; walking them all is slow, trips the rate limit,
// and MangaDex rejects offset+limit > 10000 outright.
const mangadexSearchMaxPages = 3

// mangadexGenreTags are MangaDex tag UUIDs in FilterGenres order.
var mangadexGenreTags = []string{
	"",
	"391b0423-d847-456f-aa08-113e2d8472f3", // Action
	"87cc87cd-a395-47af-b27a-93258283bbc6", // Adventure
	"4d32cc48-9f00-4cca-9b5a-a839f0764984", // Comedy
	"b9af3a63-f058-46de-a9a0-e0c13906197a", // Drama
	"cdc58593-87dd-415e-bbc0-2ec27bf404cc", // Fantasy
	"ace04997-f6bd-436e-b261-779182193d3d", // Isekai
	"423e2eae-a7a2-4a8b-ac03-a8351462d71d", // Romance
	"2bd2e8d0-f146-434a-9b51-fc9ff2c5fe6a", // Shounen
	"e197df38-d0e7-43b5-9b09-2842d0c326dd", // Webtoons / Manhwa
}

func NewMangaDexProvider() *MangaDexProvider {
	return &MangaDexProvider{lang: "vi", httpClient: &http.Client{Timeout: providerTimeout}}
}

func (m *MangaDexProvider) Name() string {
	return "MangaDex"
}

// mangadexImageUserAgent identifies the client to MangaDex@Home; MangaDex
// asks for a descriptive UA and serves placeholders when a Referer is sent,
// so page downloads send no Referer.
const mangadexImageUserAgent = "Futon-App/1.0 (https://github.com/KabosuNeko/Futon)"

func (m *MangaDexProvider) imageUserAgent() string { return mangadexImageUserAgent }
func (m *MangaDexProvider) coverReferer() string   { return "https://mangadex.org" }

func (m *MangaDexProvider) SetLang(lang string) {
	m.mu.Lock()
	m.lang = lang
	m.mu.Unlock()
}

func (m *MangaDexProvider) Lang() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lang
}

// listParams returns the query shared by every manga list request. Only
// titles with chapters in the configured language are listed, since the
// chapter feed is filtered by that language too.
func (m *MangaDexProvider) listParams(limit, offset int) url.Values {
	params := url.Values{}
	params.Set("limit", fmt.Sprintf("%d", limit))
	params.Set("offset", fmt.Sprintf("%d", offset))
	params.Add("includes[]", "cover_art")
	params.Add("includes[]", "author")
	params.Add("includes[]", "artist")
	params.Add("availableTranslatedLanguage[]", m.Lang())
	return params
}

func (m *MangaDexProvider) list(ctx context.Context, params url.Values) ([]models.Manga, int, error) {
	var result mangadexListResponse
	if err := m.getJSON(ctx, mangadexBaseURL+"/manga?"+params.Encode(), &result); err != nil {
		return nil, 0, err
	}
	all := make([]models.Manga, 0, len(result.Data))
	for _, data := range result.Data {
		all = append(all, data.toManga())
	}
	return all, result.Total, nil
}

// getJSON fetches endpoint from the MangaDex API into v.
func (m *MangaDexProvider) getJSON(ctx context.Context, endpoint string, v any) error {
	resp, err := httpGet(ctx, m.httpClient, endpoint, defaultUserAgent)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		return fmt.Errorf("parse JSON: %w", err)
	}
	return nil
}

func (m *MangaDexProvider) Search(ctx context.Context, query string) ([]models.Manga, error) {
	var all []models.Manga

	for page := 0; page < mangadexSearchMaxPages; page++ {
		params := m.listParams(mangadexSearchPageLimit, page*mangadexSearchPageLimit)
		params.Set("title", query)

		batch, total, err := m.list(ctx, params)
		if err != nil {
			// Later pages are a bonus; keep what the first ones returned.
			if len(all) > 0 && !errors.Is(ctx.Err(), context.Canceled) {
				return all, nil
			}
			return nil, err
		}
		all = append(all, batch...)

		if len(batch) < mangadexSearchPageLimit {
			break
		}
		if total > 0 && len(all) >= total {
			break
		}
	}

	return all, nil
}

func (m *MangaDexProvider) FetchLatest(ctx context.Context, page int) ([]models.Manga, error) {
	ids, err := m.latestIDs(ctx, page)
	if err != nil || len(ids) == 0 {
		return nil, err // without ids, /manga would list arbitrary titles
	}
	params := m.listParams(len(ids), 0)
	params["ids[]"] = ids
	mangas, _, err := m.list(ctx, params)
	if err != nil {
		return nil, err
	}
	// The API ignores the order of ids[].
	slices.SortFunc(mangas, func(a, b models.Manga) int {
		return slices.Index(ids, a.ID) - slices.Index(ids, b.ID)
	})
	return mangas, nil
}

// latestIDs returns the manga of the newest chapters in the configured
// language, newest first. /manga cannot sort by that: updatedAt changes when
// a title's details are edited, latestUploadedChapter counts every language.
func (m *MangaDexProvider) latestIDs(ctx context.Context, page int) ([]string, error) {
	const limit = 50
	params := url.Values{
		"limit":                {strconv.Itoa(limit)},
		"offset":               {strconv.Itoa((max(1, page) - 1) * limit)},
		"translatedLanguage[]": {m.Lang()},
		"includeExternalUrl":   {"0"},
		"order[readableAt]":    {"desc"},
	}
	var result struct {
		Data []struct {
			Relationships []mangadexRelationship `json:"relationships"`
		} `json:"data"`
	}
	if err := m.getJSON(ctx, mangadexBaseURL+"/chapter?"+params.Encode(), &result); err != nil {
		return nil, err
	}
	var ids []string
	for _, chapter := range result.Data {
		for _, rel := range chapter.Relationships {
			if rel.Type == "manga" && !slices.Contains(ids, rel.ID) {
				ids = append(ids, rel.ID)
			}
		}
	}
	return ids, nil
}

func (m *MangaDexProvider) Filter(ctx context.Context, opts FilterOptions) ([]models.Manga, error) {
	if opts.Status == 0 && opts.Sort == 0 && opts.Genre == 0 {
		return m.FetchLatest(ctx, opts.Page)
	}
	page := max(1, opts.Page)
	params := m.listParams(20, (page-1)*20)

	switch opts.Status {
	case 1:
		params.Add("status[]", "ongoing")
	case 2:
		params.Add("status[]", "completed")
	}

	switch opts.Sort {
	case 1:
		params.Set("order[followedCount]", "desc")
	case 2:
		params.Set("order[rating]", "desc")
	case 3:
		params.Set("order[title]", "asc")
	default:
		params.Set("order[latestUploadedChapter]", "desc")
	}

	tag, err := genreSlug(mangadexGenreTags, opts.Genre)
	if err != nil {
		return nil, err
	}
	if tag != "" {
		params.Add("includedTags[]", tag)
	}

	mangas, _, err := m.list(ctx, params)
	return mangas, err
}

func (m *MangaDexProvider) FetchChapters(ctx context.Context, mangaID string) ([]models.Chapter, error) {
	const limit = 500
	var all []mangadexChapter
	offset := 0
	lang := m.Lang()

	for {
		endpoint := fmt.Sprintf(
			"%s/manga/%s/feed?translatedLanguage[]=%s&order[chapter]=asc&includeExternalUrl=0&limit=%d&offset=%d",
			mangadexBaseURL, url.PathEscape(mangaID), url.QueryEscape(lang), limit, offset,
		)

		var result mangadexFeedResponse
		if err := m.getJSON(ctx, endpoint, &result); err != nil {
			return nil, err
		}

		for _, data := range result.Data {
			// External chapters live on another site and have no pages here.
			if data.Attributes.ExternalURL != "" {
				continue
			}
			all = append(all, data)
		}

		if len(result.Data) < limit {
			break
		}
		offset += limit
		if result.Total > 0 && offset >= result.Total {
			break
		}
	}

	return listChapters(all), nil
}

// listChapters keeps the first upload of each chapter: several scanlation
// groups often translate the same one. In some titles the numbers restart in
// each volume; there a number in another volume is another chapter, and the
// list goes volume by volume. MangaDex's chapterNumbersResetOnNewVolume is
// false for those titles too, so only the volumes tell.
func listChapters(feed []mangadexChapter) []models.Chapter {
	volumes := make(map[string][]string) // by chapter number
	named := make(map[string]string)     // a known volume, by chapter number
	last := make(map[string]float64)     // highest volume, by chapter number
	restarts := false
	for _, data := range feed {
		n, v := data.Attributes.Chapter, data.Attributes.Volume
		if n == "" || slices.Contains(volumes[n], v) {
			continue
		}
		volumes[n] = append(volumes[n], v)
		if v == "" {
			continue
		}
		restarts = restarts || named[n] != "" && named[n] != v
		named[n] = v
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			last[n] = max(last[n], f)
		}
	}

	type placed struct {
		models.Chapter
		volume float64
	}
	var all []placed
	seen := make(map[[2]string]bool)
	current := 0.0
	for _, data := range feed {
		ch := data.toChapter()
		if ch.Number != "" {
			if restarts && len(volumes[ch.Number]) > 1 {
				ch.Volume = cmp.Or(data.Attributes.Volume, "none")
			}
			key := [2]string{ch.Number, ch.Volume}
			if seen[key] {
				continue
			}
			seen[key] = true
		}
		// The newest chapters often have no volume yet: they follow the
		// number before them, or all volumes when their number is taken.
		if v, ok := last[ch.Number]; ok {
			current = v
		}
		at := current
		if v, err := strconv.ParseFloat(data.Attributes.Volume, 64); err == nil {
			at = v
		} else if ch.Volume != "" {
			at = math.Inf(1)
		}
		all = append(all, placed{ch, at})
	}
	if restarts {
		slices.SortStableFunc(all, func(a, b placed) int { return cmp.Compare(a.volume, b.volume) })
	}
	chapters := make([]models.Chapter, len(all))
	for i, c := range all {
		chapters[i] = c.Chapter
	}
	return chapters
}

func (m *MangaDexProvider) lookupCover(ctx context.Context, mangaID string) (string, error) {
	endpoint := fmt.Sprintf("%s/manga/%s?includes[]=cover_art", mangadexBaseURL, url.PathEscape(mangaID))
	var result struct {
		Data mangadexManga `json:"data"`
	}
	if err := m.getJSON(ctx, endpoint, &result); err != nil {
		return "", err
	}
	return result.Data.toManga().CoverURL, nil
}

// FetchPages lists the original images of a chapter.
func (m *MangaDexProvider) FetchPages(ctx context.Context, chapterID string) ([]string, error) {
	atHome, err := m.atHome(ctx, chapterID)
	if err != nil {
		return nil, err
	}
	return atHome.urls("data", atHome.Chapter.Data), nil
}

// readerPages lists the reduced images: the originals are PNGs of 1 to 3 MB
// and wider than most terminals show.
func (m *MangaDexProvider) readerPages(ctx context.Context, chapterID string) ([]string, error) {
	atHome, err := m.atHome(ctx, chapterID)
	if err != nil {
		return nil, err
	}
	if len(atHome.Chapter.DataSaver) == 0 {
		return atHome.urls("data", atHome.Chapter.Data), nil
	}
	return atHome.urls("data-saver", atHome.Chapter.DataSaver), nil
}

func (m *MangaDexProvider) atHome(ctx context.Context, chapterID string) (mangadexAtHomeResponse, error) {
	var result mangadexAtHomeResponse
	err := m.getJSON(ctx, fmt.Sprintf("%s/at-home/server/%s", mangadexBaseURL, url.PathEscape(chapterID)), &result)
	return result, err
}

func (r mangadexAtHomeResponse) urls(quality string, files []string) []string {
	urls := make([]string, len(files))
	for i, filename := range files {
		urls[i] = fmt.Sprintf("%s/%s/%s/%s", r.BaseURL, quality, r.Chapter.Hash, filename)
	}
	return urls
}

// mangadexReportURL is overridable in tests.
var mangadexReportURL = "https://api.mangadex.network/report"

// reportImage tells MangaDex how a MangaDex@Home node did, which it requires
// of clients: https://api.mangadex.org/docs/04-chapter/retrieving-chapter/
// Images from mangadex.org itself are not reported. A lost report is fine.
func (m *MangaDexProvider) reportImage(imageURL string, res imageResult, took time.Duration) {
	u, err := url.Parse(imageURL)
	if err != nil || u.Scheme != "https" || strings.Contains(u.Host, "mangadex.org") {
		return
	}
	body, err := json.Marshal(map[string]any{
		"url":      imageURL,
		"success":  res.data != nil,
		"cached":   res.cached,
		"bytes":    res.bytes,
		"duration": took.Milliseconds(),
	})
	if err != nil {
		return
	}
	endpoint := mangadexReportURL
	go func() {
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return
		}
		req.Header.Set("User-Agent", mangadexImageUserAgent)
		req.Header.Set("Content-Type", "application/json")
		if resp, err := m.httpClient.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
}

type mangadexListResponse struct {
	Data  []mangadexManga `json:"data"`
	Total int             `json:"total"`
}

type mangadexManga struct {
	ID            string                  `json:"id"`
	Attributes    mangadexMangaAttributes `json:"attributes"`
	Relationships []mangadexRelationship  `json:"relationships"`
}

type mangadexRelationship struct {
	ID         string                 `json:"id"`
	Type       string                 `json:"type"`
	Attributes *mangadexRelAttributes `json:"attributes"`
}

type mangadexRelAttributes struct {
	FileName string `json:"fileName"`
	Name     string `json:"name"`
}

type mangadexTag struct {
	Attributes struct {
		Name map[string]string `json:"name"`
	} `json:"attributes"`
}

type mangadexMangaAttributes struct {
	Title  map[string]string `json:"title"`
	Year   *int              `json:"year"`
	Status string            `json:"status"`
	Tags   []mangadexTag     `json:"tags"`
}

func (d mangadexManga) toManga() models.Manga {
	var coverURL string
	var author string
	for _, rel := range d.Relationships {
		if rel.Type == "cover_art" && rel.Attributes != nil && rel.Attributes.FileName != "" {
			coverURL = "https://uploads.mangadex.org/covers/" + d.ID + "/" + rel.Attributes.FileName + ".256.jpg"
		}
		if (rel.Type == "author" || rel.Type == "artist") && rel.Attributes != nil && rel.Attributes.Name != "" {
			if author == "" {
				author = rel.Attributes.Name
			}
		}
	}

	var year string
	if d.Attributes.Year != nil && *d.Attributes.Year > 0 {
		year = strconv.Itoa(*d.Attributes.Year)
	}

	var genres []string
	for _, tag := range d.Attributes.Tags {
		if name, ok := tag.Attributes.Name["en"]; ok && name != "" {
			genres = append(genres, name)
		}
	}

	return models.Manga{
		ID:       d.ID,
		Title:    mangadexTitle(d.Attributes.Title),
		CoverURL: coverURL,
		Author:   author,
		Year:     year,
		Status:   d.Attributes.Status,
		Genres:   genres,
	}
}

func mangadexTitle(titles map[string]string) string {
	if t, ok := titles["vi"]; ok && t != "" {
		return t
	}
	if t, ok := titles["en"]; ok && t != "" {
		return t
	}
	if t, ok := titles["ja-ro"]; ok && t != "" {
		return t
	}
	for _, t := range titles {
		if t != "" {
			return t
		}
	}
	return "Không rõ tiêu đề"
}

type mangadexFeedResponse struct {
	Data  []mangadexChapter `json:"data"`
	Total int               `json:"total"`
}

type mangadexChapter struct {
	ID         string                    `json:"id"`
	Attributes mangadexChapterAttributes `json:"attributes"`
}

type mangadexChapterAttributes struct {
	Chapter     string `json:"chapter"`
	Volume      string `json:"volume"`
	Title       string `json:"title"`
	ExternalURL string `json:"externalUrl"`
}

func (d mangadexChapter) toChapter() models.Chapter {
	return models.Chapter{
		ID:     d.ID,
		Number: d.Attributes.Chapter,
		Title:  d.Attributes.Title,
	}
}

type mangadexAtHomeResponse struct {
	BaseURL string                `json:"baseUrl"`
	Chapter mangadexAtHomeChapter `json:"chapter"`
}

type mangadexAtHomeChapter struct {
	Hash      string   `json:"hash"`
	Data      []string `json:"data"`
	DataSaver []string `json:"dataSaver"`
}
