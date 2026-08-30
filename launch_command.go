package main

import (
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// parseCommandLine splits a command line into tokens, honoring double and
// single quotes (quote contents are kept verbatim and may contain spaces).
// An unterminated quote is an error.
func parseCommandLine(line string) ([]string, error) {
	var tokens []string
	var current strings.Builder
	started := false

	flush := func() {
		if started {
			tokens = append(tokens, current.String())
			current.Reset()
			started = false
		}
	}

	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == '"' || c == '\'':
			end := strings.IndexByte(line[i+1:], c)
			if end < 0 {
				return nil, fmt.Errorf("引号 %q 未闭合", string(c))
			}
			current.WriteString(line[i+1 : i+1+end])
			started = true
			i += end + 1
		case c == ' ' || c == '\t':
			flush()
		default:
			current.WriteByte(c)
			started = true
		}
	}
	flush()
	return tokens, nil
}

// resolveLaunchProgram turns the first token of the launch command into an
// executable path:
//   - path-like values (containing a separator) must exist on disk;
//   - the bare name "dsh" uses the full dsh detection chain (DSH_PATH,
//     PATH, platform-specific variants and locations);
//   - any other bare name is looked up on PATH.
func resolveLaunchProgram(program string) (string, error) {
	program = strings.TrimSpace(program)
	if program == "" {
		return "", errors.New("启动命令缺少程序名")
	}
	if strings.ContainsRune(program, '/') || strings.ContainsRune(program, '\\') {
		if isRegularFile(program) {
			return program, nil
		}
		return "", fmt.Errorf("找不到程序文件: %s", program)
	}
	if program == "dsh" {
		return findDSHExecutable()
	}
	path, err := exec.LookPath(program)
	if err != nil {
		return "", fmt.Errorf("在 PATH 中找不到程序 %q: %w", program, err)
	}
	return path, nil
}

// probeURLFromCommand derives the URL the configured launch command is
// expected to serve on. A --port N / --port=N / -p N flag overrides the
// default port; anything else keeps DefaultDSHURL. This keeps the
// "already running" detection and the readiness probe correct when the
// user launches DSH on a non-default port.
func probeURLFromCommand(commandLine string) string {
	tokens, err := parseCommandLine(commandLine)
	if err != nil {
		return DefaultDSHURL
	}
	for i := 0; i < len(tokens); i++ {
		tok := tokens[i]
		switch {
		case tok == "--port" || tok == "-p":
			if i+1 < len(tokens) {
				if port, ok := parsePort(tokens[i+1]); ok {
					return loopbackURL(port)
				}
			}
		case strings.HasPrefix(tok, "--port="):
			if port, ok := parsePort(strings.TrimPrefix(tok, "--port=")); ok {
				return loopbackURL(port)
			}
		}
	}
	return DefaultDSHURL
}

// parsePort parses a TCP port number in the range 1-65535.
func parsePort(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < 1 || n > 65535 {
		return 0, false
	}
	return n, true
}

// loopbackURL formats a loopback HTTP URL for the given port.
func loopbackURL(port int) string {
	return fmt.Sprintf("http://127.0.0.1:%d/", port)
}
