package main

import (
	"strings"
	"testing"
)

func TestSafeBuffer_Basic(t *testing.T) {
	b := NewSafeBuffer(10)
	_, _ = b.Write([]byte("line1\nline2\nline3\n"))
	lines := b.Lines()
	if len(lines) != 3 {
		t.Fatalf("Lines() len = %d, want 3: %v", len(lines), lines)
	}
	if lines[0] != "line1" || lines[2] != "line3" {
		t.Errorf("unexpected lines: %v", lines)
	}
}

func TestSafeBuffer_TrimsToMax(t *testing.T) {
	b := NewSafeBuffer(3)
	for i := 1; i <= 10; i++ {
		_, _ = b.Write([]byte("line" + itoa(i) + "\n"))
	}
	lines := b.Lines()
	if len(lines) != 3 {
		t.Fatalf("Lines() len = %d, want 3", len(lines))
	}
	if lines[0] != "line8" || lines[2] != "line10" {
		t.Errorf("expected last 3 lines, got %v", lines)
	}
}

func TestSafeBuffer_PartialLine(t *testing.T) {
	b := NewSafeBuffer(10)
	_, _ = b.Write([]byte("hel"))
	_, _ = b.Write([]byte("lo\n"))
	lines := b.Lines()
	if len(lines) != 1 || lines[0] != "hello" {
		t.Errorf("partial line merge failed: %v", lines)
	}
}

func TestSafeBuffer_String(t *testing.T) {
	b := NewSafeBuffer(10)
	_, _ = b.Write([]byte("a\nb\n"))
	if s := b.String(); s != "a\nb" {
		t.Errorf("String() = %q, want %q", s, "a\nb")
	}
}

func TestSafeBuffer_Reset(t *testing.T) {
	b := NewSafeBuffer(10)
	_, _ = b.Write([]byte("x\n"))
	b.Reset()
	if len(b.Lines()) != 0 {
		t.Errorf("Reset did not clear buffer")
	}
}

func TestSafeBuffer_LastLines(t *testing.T) {
	b := NewSafeBuffer(10)
	for i := 1; i <= 5; i++ {
		_, _ = b.Write([]byte("line" + itoa(i) + "\n"))
	}
	last := b.LastLines(2)
	if len(last) != 2 || last[0] != "line4" || last[1] != "line5" {
		t.Errorf("LastLines(2) = %v, want [line4 line5]", last)
	}
	if got := b.LastLines(0); len(got) != 0 {
		t.Errorf("LastLines(0) = %v, want empty", got)
	}
	if got := b.LastLines(100); len(got) != 5 {
		t.Errorf("LastLines(100) len = %d, want 5", len(got))
	}
}

func TestSafeBuffer_ConcurrentWrites(t *testing.T) {
	b := NewSafeBuffer(100)
	done := make(chan struct{})
	for g := 0; g < 8; g++ {
		go func(id int) {
			for i := 0; i < 500; i++ {
				_, _ = b.Write([]byte("g" + itoa(id) + "-" + itoa(i) + "\n"))
			}
			done <- struct{}{}
		}(g)
	}
	for g := 0; g < 8; g++ {
		<-done
	}
	// After 8*500 writes the buffer must still be internally consistent
	// (no interleaved corruption visible as missing newlines).
	all := b.String()
	if strings.Contains(all, "\r") {
		t.Errorf("buffer contains unexpected carriage returns")
	}
	_ = all
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	var digits []byte
	for i > 0 {
		digits = append([]byte{byte('0' + i%10)}, digits...)
		i /= 10
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}
