package main

import "testing"

func TestValidateDSHURL_Valid(t *testing.T) {
	valid := []string{
		"http://127.0.0.1:3080/",
		"http://127.0.0.1:3080",
		"http://localhost:3080/",
		"http://localhost:3080/some/path?x=1",
		"http://[::1]:3080/",
		"https://127.0.0.1:9443/",
	}
	for _, u := range valid {
		got, err := validateDSHURL(u)
		if err != nil {
			t.Errorf("validateDSHURL(%q) unexpected error: %v", u, err)
			continue
		}
		if got == "" {
			t.Errorf("validateDSHURL(%q) returned empty", u)
		}
	}
}

func TestValidateDSHURL_Invalid(t *testing.T) {
	invalid := []string{
		"",
		"not a url",
		"ftp://127.0.0.1:21/",
		"javascript:alert(1)",
		"http://192.168.1.10:3080/",
		"http://10.0.0.1:3080/",
		"http://example.com:3080/",
		"http://evil.com/",
		"http://127.0.0.1",        // no port
		"http://localhost",        // no port
		"http:///path",            // no host
		"http://127.0.0.1:99999/", // invalid port
	}
	for _, u := range invalid {
		if _, err := validateDSHURL(u); err == nil {
			t.Errorf("validateDSHURL(%q) expected error, got nil", u)
		}
	}
}

func TestValidateDSHURL_RejectsRemoteHost(t *testing.T) {
	// The security requirement: output from dsh must never navigate the
	// WebView to a remote host.
	remote := []string{
		"http://203.0.113.5:3080/",
		"https://example.org/",
		"http://192.168.0.1:8080/",
		"http://10.1.2.3:8080/",
		"http://172.16.0.1:8080/",
	}
	for _, u := range remote {
		if _, err := validateDSHURL(u); err == nil {
			t.Errorf("validateDSHURL(%q) should reject remote host", u)
		}
	}
}

func TestNormalizeDSHURL(t *testing.T) {
	cases := map[string]string{
		"http://127.0.0.1:3080":      "http://127.0.0.1:3080/",
		"http://127.0.0.1:3080/":     "http://127.0.0.1:3080/",
		"http://localhost:3080":      "http://localhost:3080/",
		"http://localhost:3080/path": "http://localhost:3080/path",
		"":                           DefaultDSHURL,
	}
	for in, want := range cases {
		if got := normalizeDSHURL(in); got != want {
			t.Errorf("normalizeDSHURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestURLHasToken(t *testing.T) {
	with := []string{
		"http://127.0.0.1:3080/?token=hlHqCUvZ-BaRihzrQYsJi3FUjqdZQ2JKJxKBmTE-GAs",
		"http://localhost:3080/?token=abc",
		"http://127.0.0.1:3080/path?x=1&token=abc",
	}
	for _, u := range with {
		if !urlHasToken(u) {
			t.Errorf("urlHasToken(%q) = false, want true", u)
		}
	}
	without := []string{
		"",
		"http://127.0.0.1:3080/",
		"http://127.0.0.1:3080/?foo=bar",
		"http://127.0.0.1:3080/?token=", // empty token
		"not a url",
	}
	for _, u := range without {
		if urlHasToken(u) {
			t.Errorf("urlHasToken(%q) = true, want false", u)
		}
	}
}
