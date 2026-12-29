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
	"testing/synctest"
	"time"
)

// serveInMemory answers every request with handler, without the network: a
// synctest clock stands still while a goroutine waits for a socket.
func serveInMemory(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		handler(w, r)
		if err := r.Context().Err(); err != nil {
			return nil, err
		}
		return w.Result(), nil
	})
}

func TestHTTPGetRetriesServerErrors(t *testing.T) {
	attempts := 0
	serveInMemory(t, func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts <= providerMaxRetries {
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		resp, err := httpGet(t.Context(), http.DefaultClient, "http://source.example", "test")
		if err != nil {
			t.Fatalf("httpGet error: %v", err)
		}
		resp.Body.Close()
		if took := time.Since(start); attempts != 3 || took != 1500*time.Millisecond {
			t.Errorf("%d attempts in %v, want 3 with waits of 0.5s and 1s", attempts, took)
		}
	})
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
	old := http.DefaultTransport
	defer func() { http.DefaultTransport = old }()
	http.DefaultTransport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("connection refused")
	})
	synctest.Test(t, func(t *testing.T) {
		_, err := httpGet(t.Context(), http.DefaultClient, "http://source.example/manga?availableTranslatedLanguage%5B%5D=vi&includes%5B%5D=cover_art", "test")
		if err == nil {
			t.Fatal("expected a connection error")
		}
		if msg := err.Error(); strings.Contains(msg, "includes") || !strings.Contains(msg, "source.example: connection refused") {
			t.Errorf("error should name the host and the cause, not the full URL: %q", msg)
		}
	})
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
	serveInMemory(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "45")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		_, err := httpGet(t.Context(), http.DefaultClient, "http://source.example", "test")
		if took := time.Since(start); err == nil || !strings.Contains(err.Error(), "45s") || took != 0 {
			t.Errorf("err = %v after %v, want the wait reported at once", err, took)
		}
	})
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
