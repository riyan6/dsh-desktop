package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"time"
)

// probeTimeout is the timeout for a single HTTP probe request.
const probeTimeout = 800 * time.Millisecond

// probeDSHWeb reports whether the URL hosts a reachable HTTP service.
//
// Any HTTP response (2xx, 3xx, 4xx, 5xx) counts as "reachable": we only
// want to know whether an HTTP server is listening, not whether the
// business endpoint returned 200.
//
// Note: this only proves an HTTP endpoint is reachable; it does not prove
// the endpoint is DSH. See dev.md §9.
func probeDSHWeb(url string) bool {
	return probeDSHWebWithTimeout(url, probeTimeout)
}

// probeDSHWebWithTimeout is probeDSHWeb with an explicit timeout, useful
// for tests and for the readiness loop.
func probeDSHWebWithTimeout(url string, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return false
	}
	// Ask the server not to send the full body; we only care about the
	// response headers arriving.
	req.Header.Set("Connection", "close")

	client := &http.Client{Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	// Drain a small amount and always close so the connection is reusable.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	_ = resp.Body.Close()
	return true
}

// logProbeFailure logs a probe failure at debug level (not an error: a
// failed probe is expected while the server is still starting).
func logProbeFailure(url string, err error) {
	slog.Debug("probe failed", "url", url, "error", err)
}
