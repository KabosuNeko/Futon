package api

import (
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPGetRetriesServerErrors(t *testing.T) {
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		w.Write([]byte("ok"))
	}))
	defer srv.Close()

	resp, err := httpGet(context.Background(), http.DefaultClient, srv.URL, "test")
	if err != nil {
		t.Fatalf("httpGet error: %v", err)
	}
	resp.Body.Close()
	if attempts != 2 {
		t.Errorf("attempts = %d, want 2 (one retry)", attempts)
	}
}

func TestHTTPDoStopsRetryingWhenCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		cancel() // during the wait before the retry
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	if _, err := httpGet(ctx, http.DefaultClient, srv.URL, "test"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if attempts != 1 {
		t.Errorf("attempts = %d, want 1 (no retry after cancel)", attempts)
	}
}

func TestNetworkErrorOmitsFullURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	addr := srv.URL
	srv.Close() // nothing listens any more: connection refused

	_, err := httpGet(context.Background(), &http.Client{Timeout: time.Second}, addr+"/manga?availableTranslatedLanguage%5B%5D=vi&includes%5B%5D=cover_art", "test")
	if err == nil {
		t.Fatal("expected a connection error")
	}
	if msg := err.Error(); strings.Contains(msg, "includes") || !strings.Contains(msg, strings.TrimPrefix(addr, "http://")) {
		t.Errorf("error should name the host, not the full URL: %q", msg)
	}
}

func TestHTTPDoWaitsOutARateLimitOnce(t *testing.T) {
	attempts, always := 0, false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if always || attempts == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
		}
	}))
	defer srv.Close()

	resp, err := httpGet(context.Background(), http.DefaultClient, srv.URL, "test")
	if err != nil {
		t.Fatalf("err = %v, want the second request to succeed", err)
	}
	resp.Body.Close()

	attempts, always = 0, true
	if _, err := httpGet(context.Background(), http.DefaultClient, srv.URL, "test"); err == nil || attempts != 2 {
		t.Errorf("err = %v after %d requests, want an error after 2: hammering gets the IP banned", err, attempts)
	}
}

func TestRateLimitWait(t *testing.T) {
	now := time.Unix(1000, 0)
	for _, c := range []struct {
		header, value string
		want          time.Duration
	}{
		{"Retry-After", "7", 7 * time.Second},
		{"X-RateLimit-Retry-After", "1004", 4 * time.Second},
		{"X-RateLimit-Retry-After", "900", 0},
		{"X-Other", "1", 2 * time.Second},
	} {
		h := http.Header{}
		h.Set(c.header, c.value)
		if got := rateLimitWait(h, now); got != c.want {
			t.Errorf("%s: %s = %v, want %v", c.header, c.value, got, c.want)
		}
	}
}

func TestLongRateLimitIsReported(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "45")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()
	start := time.Now()
	_, err := httpGet(context.Background(), http.DefaultClient, srv.URL, "test")
	if err == nil || !strings.Contains(err.Error(), "45s") || time.Since(start) > 2*time.Second {
		t.Errorf("err = %v after %v, want the wait reported at once", err, time.Since(start))
	}
}

func TestHugeResponseIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		// A few KB on the wire can unpack to gigabytes.
		w.Header().Set("Content-Encoding", "gzip")
		zw := gzip.NewWriter(w)
		zw.Write(make([]byte, maxResponseBytes+1))
		zw.Close()
	}))
	defer srv.Close()
	resp, err := httpGet(context.Background(), srv.Client(), srv.URL, "test")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if n, err := io.Copy(io.Discard, resp.Body); err == nil {
		t.Errorf("read %d bytes without an error", n)
	}
}
