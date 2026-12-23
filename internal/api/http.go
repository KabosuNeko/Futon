package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

func httpGet(ctx context.Context, client *http.Client, endpoint, userAgent string) (*http.Response, error) {
	return httpDo(ctx, client, func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return nil, fmt.Errorf("tạo request: %w", err)
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,image/avif,image/webp,*/*;q=0.8")
		req.Header.Set("Accept-Language", "vi-VN,vi;q=0.9,en-US;q=0.8,en;q=0.7")
		return req, nil
	})
}

// RateLimitError is an HTTP 429; Wait is how long the server asks to wait.
type RateLimitError struct{ Wait time.Duration }

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("HTTP 429: nguồn giới hạn số yêu cầu, thử lại sau %v", e.Wait.Round(time.Second))
}

type rateLimitNotice struct{}

// WithRateLimitNotice returns a context whose requests call notify before they
// wait out a rate limit. Page downloads call it from several goroutines.
func WithRateLimitNotice(ctx context.Context, notify func(wait time.Duration)) context.Context {
	return context.WithValue(ctx, rateLimitNotice{}, notify)
}

// WaitRateLimit waits out a rate limit, or until ctx is cancelled.
func WaitRateLimit(ctx context.Context, d time.Duration) error {
	if notify, ok := ctx.Value(rateLimitNotice{}).(func(time.Duration)); ok {
		notify(d)
	}
	return sleepCtx(ctx, d)
}

// httpDo retries network errors and 5xx responses with incremental backoff,
// and a 429 once, after the wait the server asks for.
// The builder runs per attempt so POST bodies and headers are rebuilt fresh;
// it must attach ctx to the request. A cancelled ctx stops retrying at once.
func httpDo(ctx context.Context, client *http.Client, build func() (*http.Request, error)) (*http.Response, error) {
	var lastErr error
	rateLimited := false
	for attempt := 0; attempt <= providerMaxRetries; attempt++ {
		if attempt > 0 {
			if err := sleepCtx(ctx, time.Duration(attempt)*500*time.Millisecond); err != nil {
				return nil, err
			}
		}
		req, err := build()
		if err != nil {
			return nil, err
		}

		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			lastErr = fmt.Errorf("không kết nối được %s: %w", req.URL.Host, unwrapURLError(err))
			continue
		}
		if resp.StatusCode >= 500 && resp.StatusCode < 600 {
			resp.Body.Close()
			lastErr = fmt.Errorf("HTTP %d", resp.StatusCode)
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests {
			resp.Body.Close()
			wait := rateLimitWait(resp.Header, time.Now())
			if rateLimited || wait > maxRateLimitWait {
				return nil, &RateLimitError{Wait: wait}
			}
			rateLimited = true
			if err := WaitRateLimit(ctx, wait); err != nil {
				return nil, err
			}
			attempt = -1 // the next request is a fresh one, without backoff
			continue
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		resp.Body = http.MaxBytesReader(nil, resp.Body, maxResponseBytes)
		return resp, nil
	}
	return nil, lastErr
}

// maxResponseBytes caps one page or API reply, unpacked: a small gzip body can
// grow to gigabytes. Real ones stay under a few MB.
const maxResponseBytes = 16 << 20

// maxRateLimitWait is the longest a request waits out a 429. Longer waits are
// reported: the user can do something else meanwhile.
const maxRateLimitWait = 10 * time.Second

// rateLimitWait reads how long a 429 response asks to wait: Retry-After in
// seconds, or MangaDex's X-RateLimit-Retry-After, a Unix time.
func rateLimitWait(h http.Header, now time.Time) time.Duration {
	if s, err := strconv.Atoi(h.Get("Retry-After")); err == nil && s >= 0 {
		return time.Duration(s) * time.Second
	}
	if ts, err := strconv.ParseInt(h.Get("X-RateLimit-Retry-After"), 10, 64); err == nil {
		return max(0, time.Unix(ts, 0).Sub(now))
	}
	return 2 * time.Second
}

// unwrapURLError drops the *url.Error wrapper, whose message repeats the full
// request URL; the UI shows the host and the underlying cause instead.
func unwrapURLError(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

// sleepCtx waits for d or until ctx is cancelled.
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
