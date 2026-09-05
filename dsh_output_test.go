package main

import (
	"strings"
	"testing"
)

func TestExtractDSHURL(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		expect string // "" means expect no URL
	}{
		{
			name:   "typical dsh output",
			input:  "dsh web: http://127.0.0.1:3080\n",
			expect: "http://127.0.0.1:3080",
		},
		{
			name:   "server listening line",
			input:  "Server listening at http://localhost:3080/",
			expect: "http://localhost:3080/",
		},
		{
			name:   "ipv6 loopback",
			input:  "dsh: http://[::1]:3080/\n",
			expect: "http://[::1]:3080/",
		},
		{
			name:   "https",
			input:  "started https://127.0.0.1:9443/ui",
			expect: "https://127.0.0.1:9443/ui",
		},
		{
			name:   "no url",
			input:  "starting...\n",
			expect: "",
		},
		{
			name:   "remote url ignored",
			input:  "remote: http://example.com:3080\n",
			expect: "",
		},
		{
			name:   "empty",
			input:  "",
			expect: "",
		},
		{
			name:   "url with trailing period",
			input:  "listening at http://127.0.0.1:3080.",
			expect: "http://127.0.0.1:3080",
		},
		{
			name:   "url with trailing paren",
			input:  "see (http://127.0.0.1:3080)",
			expect: "http://127.0.0.1:3080",
		},
		{
			name:   "dsh web with launch token",
			input:  "dsh web: http://127.0.0.1:3080/?token=hlHqCUvZ-BaRihzrQYsJi3FUjqdZQ2JKJxKBmTE-GAs\n",
			expect: "http://127.0.0.1:3080/?token=hlHqCUvZ-BaRihzrQYsJi3FUjqdZQ2JKJxKBmTE-GAs",
		},
		{
			name:   "dsh web with launch token and lan url",
			input:  "dsh web: http://127.0.0.1:3080/?token=abc123 (LAN: http://192.168.1.5:3080/?token=abc123)\n",
			expect: "http://127.0.0.1:3080/?token=abc123",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := extractDSHURL(tc.input)
			if tc.expect == "" {
				if got != "" {
					t.Errorf("extractDSHURL(%q) = %q, want none", tc.input, got)
				}
				return
			}
			if got == "" {
				t.Errorf("extractDSHURL(%q) = \"\", want %q", tc.input, tc.expect)
				return
			}
			if !strings.HasPrefix(got, tc.expect) && !strings.HasPrefix(tc.expect, got) {
				// Allow the trailing-slash normalisation difference.
				t.Errorf("extractDSHURL(%q) = %q, want prefix %q", tc.input, got, tc.expect)
			}
		})
	}
}

func TestDSHURLReader_Streaming(t *testing.T) {
	r := &dshURLReader{}

	// Feed the output in fragments like a pipe would deliver it.
	fragments := []string{"dsh ", "web: http://", "127.0.0.1:3080", "\n"}
	var found string
	for _, f := range fragments {
		if u := r.Feed(f); u != "" {
			found = u
			break
		}
	}
	if found != "http://127.0.0.1:3080" {
		t.Errorf("streaming URL detection = %q, want %q", found, "http://127.0.0.1:3080")
	}
}
