package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/KabosuNeko/Futon/internal/models"
)

// BenchmarkFeedWithAHangingSource is how long the feed cannot load its next
// page when one source accepts connections and never answers. One run is
// enough: go test ./internal/api -run '^$' -bench HangingSource -benchtime 1x
func BenchmarkFeedWithAHangingSource(b *testing.B) {
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	hung := NewBaoTangTruyenProvider()
	hung.baseURL = srv.URL
	ok := fakeProvider{name: "OK", manga: []models.Manga{{ID: "1"}}}
	for b.Loop() {
		drain(LatestAll(context.Background(), []MangaProvider{ok, hung}, 1))
	}
}
