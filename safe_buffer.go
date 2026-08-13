package main

import (
	"bytes"
	"strings"
	"sync"
)

// SafeBuffer is a concurrency-safe writer that keeps a bounded history of
// the last maxLines lines. It is used to capture dsh stdout/stderr without
// risking a pipe deadlock and without unbounded memory growth.
type SafeBuffer struct {
	mu       sync.Mutex
	lines    []string
	maxLines int
	pending  string // incomplete line at the tail (no trailing '\n' yet)
}

// NewSafeBuffer creates a SafeBuffer holding at most maxLines lines.
func NewSafeBuffer(maxLines int) *SafeBuffer {
	if maxLines < 1 {
		maxLines = 1
	}
	return &SafeBuffer{
		lines:    make([]string, 0, maxLines),
		maxLines: maxLines,
	}
}

// Write implements io.Writer. It splits incoming data on newlines and keeps
// the most recent maxLines complete lines plus a trailing partial line.
func (b *SafeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	data := b.pending + string(p)
	b.pending = ""

	for {
		idx := strings.IndexByte(data, '\n')
		if idx < 0 {
			// No newline: keep the remainder as a pending partial line.
			b.pending = data
			break
		}
		b.appendLine(data[:idx])
		data = data[idx+1:]
	}
	b.trim()
	return len(p), nil
}

func (b *SafeBuffer) appendLine(line string) {
	b.lines = append(b.lines, line)
}

func (b *SafeBuffer) trim() {
	if len(b.lines) > b.maxLines {
		overflow := len(b.lines) - b.maxLines
		b.lines = append([]string(nil), b.lines[overflow:]...)
	}
}

// Lines returns a copy of the buffered lines (including any pending
// partial line).
func (b *SafeBuffer) Lines() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, 0, len(b.lines)+1)
	out = append(out, b.lines...)
	if b.pending != "" {
		out = append(out, b.pending)
	}
	return out
}

// String returns the buffered content joined with newlines.
func (b *SafeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	var buf bytes.Buffer
	for i, line := range b.lines {
		if i > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(line)
	}
	if b.pending != "" {
		if len(b.lines) > 0 {
			buf.WriteByte('\n')
		}
		buf.WriteString(b.pending)
	}
	return buf.String()
}

// Reset clears the buffer.
func (b *SafeBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.lines = b.lines[:0]
	b.pending = ""
}

// LastLines returns up to n of the most recent lines (oldest first).
// A pending partial line counts as the last line.
func (b *SafeBuffer) LastLines(n int) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if n <= 0 {
		return []string{}
	}
	all := make([]string, 0, len(b.lines)+1)
	all = append(all, b.lines...)
	if b.pending != "" {
		all = append(all, b.pending)
	}
	if n > len(all) {
		n = len(all)
	}
	out := make([]string, n)
	copy(out, all[len(all)-n:])
	return out
}
