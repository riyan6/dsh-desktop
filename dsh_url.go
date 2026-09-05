package main

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// DefaultDSHURL is the default DSH Web address.
const DefaultDSHURL = "http://127.0.0.1:3080/"

// allowedDSHSchemes lists the schemes the app is allowed to navigate to.
var allowedDSHSchemes = map[string]bool{
	"http":  true,
	"https": true,
}

// allowedDSHHosts lists the loopback hostnames the app is allowed to
// navigate to. DSH output must never cause the WebView to load a remote site.
var allowedDSHHosts = map[string]bool{
	"127.0.0.1": true,
	"localhost": true,
	"::1":       true,
}

// validateDSHURL parses and validates a URL emitted by DSH.
//
// It verifies the scheme, the hostname and that a port is present (or the
// URL already carries one), so that arbitrary output from dsh can never
// make the WebView navigate to a non-loopback address.
func validateDSHURL(raw string) (string, error) {
	if raw == "" {
		return "", fmt.Errorf("empty URL")
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid URL %q: %w", raw, err)
	}
	if u.Scheme == "" {
		return "", fmt.Errorf("URL %q has no scheme", raw)
	}
	if !allowedDSHSchemes[strings.ToLower(u.Scheme)] {
		return "", fmt.Errorf("URL %q uses disallowed scheme %q", raw, u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return "", fmt.Errorf("URL %q has no host", raw)
	}
	host = strings.ToLower(host)
	if !allowedDSHHosts[host] {
		return "", fmt.Errorf("URL %q host %q is not a loopback address", raw, host)
	}
	if u.Port() == "" {
		return "", fmt.Errorf("URL %q has no port", raw)
	}
	// url.Parse accepts out-of-range ports; reject them explicitly.
	port := u.Port()
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", fmt.Errorf("URL %q has invalid port %q", raw, port)
	}
	return u.String(), nil
}

// urlHasToken reports whether the URL carries a non-empty ?token= query
// parameter. dsh web (>= 0.1.2-rc.1) prints its random per-process launch
// token in the URL it emits on startup; only a URL with that token can
// authenticate the WebView against the running dsh process.
func urlHasToken(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return u.Query().Get("token") != ""
}

// isLoopbackHost reports whether host is one of the allowed loopback hosts.
func isLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	return allowedDSHHosts[host]
}

// normalizeDSHURL ensures a validated DSH URL ends with a trailing slash
// when it points at a bare origin, so the WebView gets a clean path.
func normalizeDSHURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return DefaultDSHURL
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if u.Path == "" && u.RawQuery == "" && u.Fragment == "" {
		u.Path = "/"
	}
	return u.String()
}

// isPortInUse reports whether something is listening on the given TCP port
// on loopback. It is used to produce a readable error for port conflicts.
func isPortInUse(hostport string) bool {
	conn, err := net.DialTimeout("tcp", hostport, probeTimeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}
