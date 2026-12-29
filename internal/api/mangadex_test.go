package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func newMangaDexTestServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	old := mangadexBaseURL
	mangadexBaseURL = srv.URL
	t.Cleanup(func() { mangadexBaseURL = old })
}

func mangaJSON(t *testing.T, items int, total int) []byte {
	t.Helper()
	resp := mangadexListResponse{Total: total}
	for i := 0; i < items; i++ {
		resp.Data = append(resp.Data, mangadexManga{
			ID: fmt.Sprintf("id-%d", i),
			Attributes: mangadexMangaAttributes{
				Title: map[string]string{"en": fmt.Sprintf("Manga %d", i)},
			},
		})
	}
	b, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("mangaJSON marshal: %v", err)
	}
	return b
}

func TestMangaDexSearchPaginates(t *testing.T) {
	var mu sync.Mutex
	var offsets []int

	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("limit") != "100" {
			t.Errorf("limit = %q, want 100", r.URL.Query().Get("limit"))
		}
		offset := 0
		fmt.Sscanf(r.URL.Query().Get("offset"), "%d", &offset)
		mu.Lock()
		offsets = append(offsets, offset)
		mu.Unlock()

		// Page 1: full page (100). Page 2: partial (25). Total = 125.
		items := 100
		if offset > 0 {
			items = 25
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(mangaJSON(t, items, 125))
	})

	m := NewMangaDexProvider()
	results, err := m.Search(context.Background(), "naruto")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(results) != 125 {
		t.Errorf("len(results) = %d, want 125", len(results))
	}
	mu.Lock()
	defer mu.Unlock()
	if len(offsets) != 2 || offsets[0] != 0 || offsets[1] != 100 {
		t.Errorf("offsets = %v, want [0 100]", offsets)
	}
}

func TestMangaDexSearchSinglePage(t *testing.T) {
	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(mangaJSON(t, 3, 3))
	})

	m := NewMangaDexProvider()
	results, err := m.Search(context.Background(), "one piece")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(results) != 3 {
		t.Errorf("len(results) = %d, want 3", len(results))
	}
	if results[0].Title != "Manga 0" {
		t.Errorf("results[0].Title = %q, want %q", results[0].Title, "Manga 0")
	}
}

func TestMangaDexSearchStopsAtTotal(t *testing.T) {
	// Full page returned with total == items: loop must stop without an extra request.
	requests := 0
	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests++
		if requests > 1 {
			t.Fatalf("expected 1 request, got %d", requests)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write(mangaJSON(t, 100, 100))
	})

	m := NewMangaDexProvider()
	results, err := m.Search(context.Background(), "naruto")
	if err != nil {
		t.Fatalf("Search() error = %v", err)
	}
	if len(results) != 100 {
		t.Errorf("len(results) = %d, want 100", len(results))
	}
}

func TestMangaDexSearchHTTPError(t *testing.T) {
	serveInMemory(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})
	synctest.Test(t, func(t *testing.T) {
		if _, err := NewMangaDexProvider().Search(t.Context(), "naruto"); err == nil || !strings.Contains(err.Error(), "HTTP 500") {
			t.Errorf("Search() error = %v, want HTTP 500", err)
		}
	})
}

func TestMangaDexCoverURLParsing(t *testing.T) {
	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"data": [
				{
					"id": "manga-123",
					"attributes": {"title": {"en": "Test Manga"}},
					"relationships": [
						{
							"id": "cover-456",
							"type": "cover_art",
							"attributes": {"fileName": "cover.jpg"}
						}
					]
				}
			],
			"total": 1
		}`))
	})

	p := NewMangaDexProvider()
	mangas, err := p.Search(context.Background(), "test")
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(mangas) != 1 {
		t.Fatalf("expected 1 manga, got %d", len(mangas))
	}
	expectedCover := "https://uploads.mangadex.org/covers/manga-123/cover.jpg.256.jpg"
	if mangas[0].CoverURL != expectedCover {
		t.Errorf("CoverURL = %q, want %q", mangas[0].CoverURL, expectedCover)
	}
}

func TestMangaDexFetchChaptersUsesBaseURLAndLanguage(t *testing.T) {
	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/manga/manga-1/feed" {
			t.Errorf("path = %q, want /manga/manga-1/feed", r.URL.Path)
		}
		if got := r.URL.Query()["translatedLanguage[]"]; len(got) != 1 || got[0] != "en" {
			t.Errorf("translatedLanguage[] = %v, want [en]", got)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"data": [{"id": "ch-1", "attributes": {"chapter": "12", "title": "Opening"}}],
			"total": 1
		}`))
	})

	p := NewMangaDexProvider()
	p.SetLang("en")
	chapters, err := p.FetchChapters(context.Background(), "manga-1")
	if err != nil {
		t.Fatalf("FetchChapters error: %v", err)
	}
	if len(chapters) != 1 || chapters[0].ID != "ch-1" || chapters[0].Number != "12" {
		t.Fatalf("unexpected chapters: %+v", chapters)
	}
}

func TestMangaDexFetchPagesUsesBaseURL(t *testing.T) {
	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/at-home/server/ch-1" {
			t.Errorf("path = %q, want /at-home/server/ch-1", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"baseUrl": "https://cdn.example",
			"chapter": {"hash": "abc", "data": ["1.jpg", "2.png"]}
		}`))
	})

	p := NewMangaDexProvider()
	urls, err := p.FetchPages(context.Background(), "ch-1")
	if err != nil {
		t.Fatalf("FetchPages error: %v", err)
	}
	want := []string{"https://cdn.example/data/abc/1.jpg", "https://cdn.example/data/abc/2.png"}
	if len(urls) != len(want) {
		t.Fatalf("urls = %v, want %v", urls, want)
	}
	for i := range want {
		if urls[i] != want[i] {
			t.Errorf("urls[%d] = %q, want %q", i, urls[i], want[i])
		}
	}
}

func TestMangaDexLatestFollowsNewestChapters(t *testing.T) {
	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch r.URL.Path {
		case "/chapter":
			if q.Get("order[readableAt]") != "desc" || q.Get("translatedLanguage[]") != "vi" {
				t.Errorf("chapter query = %v", q)
			}
			if q.Get("offset") != "50" {
				fmt.Fprint(w, `{"data":[]}`)
				return
			}
			fmt.Fprint(w, `{"data":[
				{"relationships":[{"id":"g","type":"scanlation_group"},{"id":"id-1","type":"manga"}]},
				{"relationships":[{"id":"id-0","type":"manga"}]},
				{"relationships":[{"id":"id-1","type":"manga"}]}]}`)
		case "/manga":
			if ids := q["ids[]"]; len(ids) != 2 {
				t.Errorf("ids = %v, want id-1 and id-0 once each", ids)
			}
			w.Write(mangaJSON(t, 2, 2)) // answers id-0, id-1
		}
	})
	got, err := NewMangaDexProvider().FetchLatest(context.Background(), 2)
	if err != nil || len(got) != 2 || got[0].ID != "id-1" || got[1].ID != "id-0" {
		t.Errorf("latest = %+v, %v; want id-1 then id-0", got, err)
	}
	if got, err := NewMangaDexProvider().FetchLatest(context.Background(), 9); err != nil || len(got) != 0 {
		t.Errorf("past the end = %+v, %v; want nothing", got, err)
	}
}

func TestMangaDexSearchKeepsPagesWhenTimeRunsOut(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("offset") != "0" {
			<-r.Context().Done()
			return
		}
		w.Write(mangaJSON(t, 100, 300))
	})
	if got, err := NewMangaDexProvider().Search(ctx, "the"); err != nil || len(got) != 100 {
		t.Errorf("results = %d, %v; want the first page kept", len(got), err)
	}
}

func TestMangaDexKeepsChaptersThatRestartInEachVolume(t *testing.T) {
	feed := ""
	newMangaDexTestServer(t, func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, feed) })
	list := func(chapters ...string) string {
		var data []string
		for _, c := range chapters {
			f := strings.Split(c, " ") // id, volume, number
			data = append(data, fmt.Sprintf(`{"id":%q,"attributes":{"volume":%s,"chapter":%q}}`, f[0], f[1], f[2]))
		}
		feed = `{"data":[` + strings.Join(data, ",") + `]}`
		got, err := NewMangaDexProvider().FetchChapters(context.Background(), "m")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range got {
			out = append(out, c.ID+"|"+c.Volume+"|"+c.Number)
		}
		return strings.Join(out, ", ")
	}

	// The API orders equal numbers at random; b2 is another group's copy of b.
	got := list(`b "2" 1`, `a "1" 1`, `b2 "2" 1`, `j "10" 1`, `n null 1`, `c "1" 2`, `d "2" 2`, `e null 3`)
	if want := "a|1|1, c|1|2, b|2|1, d|2|2, j|10|1, n|none|1, e||3"; got != want {
		t.Errorf("restarting numbers = %q, want %q", got, want)
	}
	// New uploads often have no volume yet: they are listed on their own after
	// the volumes, also when only one volume has had their number so far.
	got = list(`a "1" 1`, `n null 1`, `b "2" 1`, `n2 null 2`, `c "1" 2`, `d "2" 2`, `n3 null 3`, `e "1" 3`)
	if want := "a|1|1, c|1|2, e|1|3, b|2|1, d|2|2, n|none|1, n2|none|2, n3|none|3"; got != want {
		t.Errorf("uploads without a volume = %q, want %q", got, want)
	}
	// A number of its own without a volume goes there too, in number order.
	got = list(`a "1" 1`, `b "2" 1`, `n null 1`, `z null 2`)
	if want := "a|1|1, b|2|1, n|none|1, z||2"; got != want {
		t.Errorf("end of a volume without tags = %q, want %q", got, want)
	}
	// Copies of one chapter, one of them without a volume, stay merged.
	if got := list(`a null 1`, `a2 "1" 1`, `b "1" 2`, `b2 "1" 2`); got != "a||1, b||2" {
		t.Errorf("one volume = %q, want one entry per number", got)
	}
}

func TestMangaDexEmptyFirstLatestPageIsAnError(t *testing.T) {
	for _, chapters := range []string{`{"data":[]}`, `{"data":[{"relationships":[{"id":"m","type":"manga"}]}]}`} {
		newMangaDexTestServer(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/chapter" {
				fmt.Fprint(w, chapters)
				return
			}
			fmt.Fprint(w, `{"data":[]}`)
		})
		if got, err := NewMangaDexProvider().FetchLatest(context.Background(), 1); err != errEmptyList {
			t.Errorf("chapters %s: latest = %+v, %v; want errEmptyList", chapters, got, err)
		}
	}
}
