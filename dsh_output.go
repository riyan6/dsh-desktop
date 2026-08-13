package main

import (
	"regexp"
	"strings"
	"sync"
)

// urlPattern matches http(s) URLs that dsh might print, e.g.
//
//	dsh web: http://127.0.0.1:3080
//	Server listening at http://localhost:3080/
//
// The pattern is deliberately broad; validation happens afterwards.
var urlPattern = regexp.MustCompile(`https?://[^\s"'<>]+`)

// extractDSHURL scans a chunk of dsh output for the first loopback URL it
// can validate. It returns the validated URL string or "".
func extractDSHURL(output string) string {
	if output == "" {
		return ""
	}
	for _, match := range urlPattern.FindAllString(output, -1) {
		// Strip a trailing punctuation character that may have been glued
		// to the URL by the terminal output.
		clean := strings.TrimRight(match, ".,;:)]}>")
		if clean == "" {
			continue
		}
		validated, err := validateDSHURL(clean)
		if err == nil {
			return validated
		}
	}
	return ""
}

// dshURLReader scans streaming output for a valid URL. It is safe for
// concurrent use: stdout and stderr are drained by two goroutines that may
// both call Feed.
type dshURLReader struct {
	mu     sync.Mutex
	buffer strings.Builder
}

// Feed appends output and returns the first validated URL found, or "".
func (r *dshURLReader) Feed(chunk string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.buffer.WriteString(chunk)
	if url := extractDSHURL(r.buffer.String()); url != "" {
		return url
	}
	return ""
}
