package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestParseCommandLine(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		want    []string
		wantErr bool
	}{
		{name: "simple", line: "dsh web", want: []string{"dsh", "web"}},
		{name: "extra spaces", line: "  dsh   web --port 3000 ", want: []string{"dsh", "web", "--port", "3000"}},
		{name: "double quotes", line: `dsh web --name "my harness"`, want: []string{"dsh", "web", "--name", "my harness"}},
		{name: "single quotes", line: "dsh web --name 'my harness'", want: []string{"dsh", "web", "--name", "my harness"}},
		{name: "empty", line: "   ", want: []string{}},
		{name: "unterminated quote", line: `dsh web "oops`, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseCommandLine(tt.line)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("parseCommandLine(%q) = %v, want error", tt.line, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseCommandLine(%q) returned error: %v", tt.line, err)
			}
			if len(got) != len(tt.want) {
				t.Fatalf("parseCommandLine(%q) = %#v, want %#v", tt.line, got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("token[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestProbeURLFromCommand(t *testing.T) {
	tests := []struct {
		command string
		want    string
	}{
		{"dsh web", DefaultDSHURL},
		{"dsh web --port 3000", "http://127.0.0.1:3000/"},
		{"dsh web --port=4545", "http://127.0.0.1:4545/"},
		{"dsh web -p 8080", "http://127.0.0.1:8080/"},
		{"dsh web --port 0", DefaultDSHURL},     // invalid port → default
		{"dsh web --port 99999", DefaultDSHURL}, // out of range → default
		{"dsh web --port", DefaultDSHURL},       // missing value → default
		{`dsh "unterminated`, DefaultDSHURL},    // parse error → default
	}
	for _, tt := range tests {
		if got := probeURLFromCommand(tt.command); got != tt.want {
			t.Errorf("probeURLFromCommand(%q) = %q, want %q", tt.command, got, tt.want)
		}
	}
}

func TestResolveLaunchProgram_UsesDSHPath(t *testing.T) {
	fake := fakeDSHExecutable(t)
	t.Setenv(dshEnvPath, fake)

	got, err := resolveLaunchProgram("dsh")
	if err != nil {
		t.Fatalf("resolveLaunchProgram(%q) returned error: %v", "dsh", err)
	}
	if got != fake {
		t.Errorf("resolveLaunchProgram = %q, want %q", got, fake)
	}
}

func TestResolveLaunchProgram_MissingPathLikeProgram(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-such-program.exe")
	if _, err := resolveLaunchProgram(missing); err == nil {
		t.Error("expected error for a non-existent path-like program")
	}
}

func TestResolveLaunchProgram_UnknownBareName(t *testing.T) {
	if _, err := resolveLaunchProgram("definitely-not-a-real-program-xyz"); err == nil {
		t.Error("expected error for an unresolvable bare program name")
	}
}

func TestNormalizeLaunchCommand(t *testing.T) {
	// Empty and blank commands resolve to the default.
	for _, in := range []string{"", "   "} {
		got, err := normalizeLaunchCommand(in)
		if err != nil || got != defaultLaunchCommand {
			t.Errorf("normalizeLaunchCommand(%q) = %q, %v; want %q, nil", in, got, err, defaultLaunchCommand)
		}
	}

	// Whitespace is trimmed, valid commands pass through.
	got, err := normalizeLaunchCommand("  dsh web --port 3000 ")
	if err != nil || got != "dsh web --port 3000" {
		t.Errorf("normalizeLaunchCommand = %q, %v; want trimmed command, nil", got, err)
	}

	// Unterminated quotes are rejected with a parse-failure message.
	if _, err := normalizeLaunchCommand(`dsh "broken`); err == nil || !strings.Contains(err.Error(), "无法解析") {
		t.Errorf("normalizeLaunchCommand(`dsh \"broken`) error = %v, want parse-failure message", err)
	}
}
