package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/KabosuNeko/Futon/internal/models"
)

// Snapshot is the cumulative result of a request fanned out over several
// providers, as of the latest provider to finish.
type Snapshot struct {
	Manga          []models.Manga
	ProviderCounts map[string]int
	ProviderErrors map[string]string
	// Err is set on the final snapshot when nothing was found and a provider
	// failed: the empty list may be that provider's fault.
	Err error
	// Final marks the last snapshot; the channel is closed after it.
	Final bool
}

// sourceDeadline bounds one provider's whole part of a request, retries
// included: the list cannot load its next page until every provider is done.
const sourceDeadline = 12 * time.Second

// SearchAll searches every provider concurrently and ranks the final snapshot.
// See fanOut.
func SearchAll(ctx context.Context, providers []MangaProvider, query string) <-chan Snapshot {
	return fanOut(ctx, providers, func(ctx context.Context, p MangaProvider) ([]models.Manga, error) { return p.Search(ctx, query) },
		func(mangas []models.Manga) { rankResults(mangas, query, providers) })
}

// LatestAll fetches a page of each provider's latest updates concurrently.
func LatestAll(ctx context.Context, providers []MangaProvider, page int) <-chan Snapshot {
	return fanOut(ctx, providers, func(ctx context.Context, p MangaProvider) ([]models.Manga, error) { return p.FetchLatest(ctx, page) }, nil)
}

// FilterAll runs a filter on every provider concurrently.
func FilterAll(ctx context.Context, providers []MangaProvider, opts FilterOptions) <-chan Snapshot {
	return fanOut(ctx, providers, func(ctx context.Context, p MangaProvider) ([]models.Manga, error) { return p.Filter(ctx, opts) }, nil)
}

// fanOut runs fetch on every provider at once and sends a cumulative snapshot
// as each one finishes, so callers can show partial results instead of
// waiting for the slowest (or a dead) provider, then a Final snapshot.
// Results are labelled with their provider. Cancelling ctx aborts the
// in-flight requests; the stream still ends with a Final snapshot. The
// channel is buffered, so an abandoned stream never blocks the workers. order,
// if not nil, sorts the final snapshot.
func fanOut(ctx context.Context, providers []MangaProvider, fetch func(context.Context, MangaProvider) ([]models.Manga, error), order func([]models.Manga)) <-chan Snapshot {
	out := make(chan Snapshot, len(providers)+1)

	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		all    []models.Manga
		counts = make(map[string]int)
		errs   = make(map[string]string)
	)
	snapshot := func() Snapshot {
		return Snapshot{
			Manga:          append([]models.Manga(nil), all...),
			ProviderCounts: maps.Clone(counts),
			ProviderErrors: maps.Clone(errs),
		}
	}

	for _, p := range providers {
		wg.Add(1)
		go func(p MangaProvider) {
			defer wg.Done()
			sourceCtx, cancel := context.WithTimeout(ctx, sourceDeadline)
			defer cancel()
			results, err := fetch(sourceCtx, p)
			if errors.Is(err, context.DeadlineExceeded) && sourceCtx.Err() != nil {
				err = fmt.Errorf("không trả lời trong %v", sourceDeadline)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs[p.Name()] = err.Error()
				counts[p.Name()] = 0
			} else {
				for i := range results {
					r := &results[i]
					r.Provider = p.Name()
					r.Title, r.Author, r.Status = CleanText(r.Title), CleanText(r.Author), CleanText(r.Status)
					for j := range r.Genres {
						r.Genres[j] = CleanText(r.Genres[j])
					}
				}
				counts[p.Name()] = len(results)
				all = append(all, results...)
			}
			out <- snapshot()
		}(p)
	}

	go func() {
		wg.Wait()
		mu.Lock()
		final := snapshot()
		final.Final = true
		if order != nil {
			order(final.Manga)
		}
		if len(errs) > 0 && len(all) == 0 {
			var msgs []string
			for _, p := range providers {
				if e, ok := errs[p.Name()]; ok {
					msgs = append(msgs, fmt.Sprintf("%s: %s", p.Name(), e))
				}
			}
			final.Err = fmt.Errorf("%s", strings.Join(msgs, "; "))
		}
		mu.Unlock()
		out <- final
		close(out)
	}()
	return out
}

// rankResults puts the titles closest to query first. Providers answer in a
// different order every time, so without it the first result is random.
func rankResults(mangas []models.Manga, query string, providers []MangaProvider) {
	source := make(map[string]int, len(providers))
	for i, p := range providers {
		source[p.Name()] = i
	}
	query = searchKey(query)
	slices.SortStableFunc(mangas, func(a, b models.Manga) int {
		tierA, lenA := matchRank(a.Title, query)
		tierB, lenB := matchRank(b.Title, query)
		return cmp.Or(cmp.Compare(tierA, tierB), cmp.Compare(lenA, lenB), cmp.Compare(source[a.Provider], source[b.Provider]))
	})
}

// matchRank grades how close title is to query, 0 being equal. Titles without
// the query (matched by another name) all get length 0, which keeps the order
// of their source.
func matchRank(title, query string) (tier, length int) {
	key := searchKey(title)
	switch {
	case key == query:
		return 0, 0
	case strings.HasPrefix(key, query):
		return 1, utf8.RuneCountInString(key)
	case strings.Contains(key, query):
		return 2, utf8.RuneCountInString(key)
	}
	return 3, 0
}

// searchKey is s in lower case with punctuation as single spaces, so that
// "One-Punch Man" equals "one punch man".
func searchKey(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r)
	}), " ")
}

// CleanText drops control characters from text that came from a source. A
// title like "x&#27;]52;c;..." would otherwise reach the terminal as an
// escape sequence (OSC 52 rewrites the clipboard).
func CleanText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
