package main

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// probeTimeout is the timeout for a single HTTP probe request.
const probeTimeout = 800 * time.Millisecond

// dshUnauthorizedBody is the fixed 401 body dsh web (>= 0.1.2-rc.1) answers
// with when a request carries neither the launch token nor a valid browser
// session cookie. The launch token itself is random per dsh process and is
// only communicated through the URL dsh prints on startup, so a bare
// origin URL always receives this response.
const dshUnauthorizedBody = "dsh web authentication required"

// probeResult classifies a single HTTP probe of a DSH web endpoint.
type probeResult struct {
	// reachable is true when any HTTP response arrived: an HTTP server is
	// listening on the URL.
	reachable bool
	// unauthorized is true when the server answered 401, i.e. it requires
	// the launch token dsh printed on startup and we navigated the bare
	// origin URL.
	unauthorized bool
	// dshUnauthorized is true when the 401 body matches dsh web's fixed
	// auth message. Only this combination proves the listener is really
	// dsh web, which the takeover path relies on before terminating the
	// foreign process.
	dshUnauthorized bool
}

// probeDSHWeb reports whether the URL hosts a reachable HTTP service.
//
// Any HTTP response (2xx, 3xx, 4xx, 5xx) counts as "reachable": we only
// want to know whether an HTTP server is listening, not whether the
// business endpoint returned 200.
//
// Note: this only proves an HTTP endpoint is reachable; it does not prove
// the endpoint is DSH. See dev.md §9.
func probeDSHWeb(url string) bool {
	return probeDSHWebDetailed(url).reachable
}

// probeDSHWebDetailed probes the URL and classifies the response. See
// probeResult for the individual flags.
func probeDSHWebDetailed(url string) probeResult {
	return probeDSHWebDetailedWithTimeout(url, probeTimeout)
}

// probeDSHWebDetailedWithTimeout is probeDSHWebDetailed with an explicit
// timeout, useful for tests and for the readiness loop.
func probeDSHWebDetailedWithTimeout(url string, timeout time.Duration) probeResult {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return probeResult{}
	}
	// Ask the server not to send the full body; we only care about the
	// response headers arriving.
	req.Header.Set("Connection", "close")

	// Do NOT follow redirects: dsh web answers a valid ?token= URL with a
	// 303 redirect to "/" (minting the session cookie), and following it
	// would land on the bare origin's 401 and misclassify the endpoint as
	// unauthorized. The first response is the meaningful one.
	client := &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	resp, err := client.Do(req)
	if err != nil {
		return probeResult{}
	}
	// Read just enough of the body to recognize dsh's auth error, then
	// always close so the connection is reusable.
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	_ = resp.Body.Close()

	result := probeResult{reachable: true}
	if resp.StatusCode == http.StatusUnauthorized {
		result.unauthorized = true
		result.dshUnauthorized = strings.Contains(string(body), dshUnauthorizedBody)
	}
	return result
}

// logProbeFailure logs a probe failure at debug level (not an error: a
// failed probe is expected while the server is still starting).
func logProbeFailure(url string, err error) {
	slog.Debug("probe failed", "url", url, "error", err)
}
