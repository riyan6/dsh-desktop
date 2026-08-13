package main

import (
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const (
	// startReadyTimeout is how long we wait for the dsh web server to
	// become reachable after launching it.
	startReadyTimeout = 15 * time.Second

	// startPollInterval is how often we probe while waiting for readiness.
	startPollInterval = 250 * time.Millisecond

	// logBufferMaxLines caps how much dsh output we keep in memory.
	logBufferMaxLines = 200
)

// DSHStatus is the JSON status pushed to the frontend.
type DSHStatus struct {
	Installed  bool   `json:"installed"`
	Running    bool   `json:"running"`
	Starting   bool   `json:"starting"`
	Executable string `json:"executable"`
	URL        string `json:"url"`
	Message    string `json:"message"`
}

// StartResult is returned by StartDSH.
type StartResult struct {
	Success bool   `json:"success"`
	URL     string `json:"url"`
	Error   string `json:"error"`
}

// DSHService is the Go service bound to the frontend.
//
// All fields that can be touched from more than one goroutine are guarded
// by mu. Only the exported methods GetStatus / RefreshStatus / StartDSH are
// exposed to the frontend bindings; helpers such as setWindow and
// terminateOwnedProcess are intentionally unexported.
type DSHService struct {
	mu sync.Mutex

	executable string
	currentURL string

	installed bool
	running   bool
	starting  bool

	// ownedProcess is the dsh process this app started (nil when dsh was
	// already running before the app launched, or when not started yet).
	ownedProcess *exec.Cmd

	mainWindow *application.WebviewWindow

	logBuffer *SafeBuffer

	// readyTimeout is how long StartDSH waits for the web server. It
	// defaults to startReadyTimeout and is overridable in tests.
	readyTimeout time.Duration

	// probeFn is the HTTP probe used by the readiness logic. It defaults
	// to probeDSHWeb and is overridable in tests so the state machine can
	// be exercised without touching real ports.
	probeFn func(url string) bool
}

// NewDSHService creates the service with an empty initial state.
func NewDSHService() *DSHService {
	return &DSHService{
		currentURL:   DefaultDSHURL,
		logBuffer:    NewSafeBuffer(logBufferMaxLines),
		readyTimeout: startReadyTimeout,
		probeFn:      probeDSHWeb,
	}
}

// ServiceName lets Wails name this service in logs.
func (s *DSHService) ServiceName() string { return "DSHService" }

// setWindow records the main window reference. Not exposed to the frontend.
func (s *DSHService) setWindow(w *application.WebviewWindow) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.mainWindow = w
}

// mainWindowRef returns the current main window without holding the lock
// across a call that may block the UI thread.
func (s *DSHService) mainWindowRef() *application.WebviewWindow {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mainWindow
}

// GetStatus returns a snapshot of the current status.
func (s *DSHService) GetStatus() DSHStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

func (s *DSHService) statusLocked() DSHStatus {
	msg := ""
	switch {
	case !s.installed:
		msg = "未检测到 DSH"
	case s.starting:
		msg = "正在启动 DSH Web..."
	case s.running:
		msg = "DSH Web 正在运行"
	default:
		msg = "DSH Web 尚未运行"
	}
	return DSHStatus{
		Installed:  s.installed,
		Running:    s.running,
		Starting:   s.starting,
		Executable: s.executable,
		URL:        s.currentURL,
		Message:    msg,
	}
}

// RefreshStatus re-runs the full detection sequence:
//  1. find dsh executable
//  2. probe DSH URL
//
// If a refresh discovers the DSH web server is now up, it navigates the
// main window to the DSH URL.
func (s *DSHService) RefreshStatus() DSHStatus {
	s.mu.Lock()
	// A refresh while starting is pointless: return current state.
	if s.starting {
		st := s.statusLocked()
		s.mu.Unlock()
		return st
	}
	s.mu.Unlock()

	// 1. Locate dsh.
	executable, err := findDSHExecutable()
	installed := err == nil

	// 2. Probe the web service.
	running := s.probeFn(DefaultDSHURL)
	url := DefaultDSHURL

	s.mu.Lock()
	s.installed = installed
	if installed {
		s.executable = executable
	} else {
		s.executable = ""
		s.logBuffer.Reset()
	}
	s.running = running
	s.currentURL = url
	st := s.statusLocked()
	s.mu.Unlock()

	if installed {
		slog.Info("DSH executable detected", "path", executable)
	} else {
		slog.Info("DSH executable not detected")
	}
	if running {
		slog.Info("DSH endpoint reachable", "url", url)
	} else {
		slog.Info("DSH endpoint not reachable", "url", url)
	}

	// If the web service is already up, jump straight to it.
	if running {
		s.navigateMainWindow(url)
	}
	return st
}

// StartDSH launches dsh web if it is not already running.
//
// The method is safe against concurrent calls: the mutex plus the starting
// flag guarantee that only one launch happens even if the user clicks the
// button ten times in a row.
func (s *DSHService) StartDSH() StartResult {
	s.mu.Lock()
	if s.starting {
		s.mu.Unlock()
		return StartResult{Success: false, Error: "正在启动中，请稍候"}
	}
	if s.running {
		s.mu.Unlock()
		// Already running: just navigate.
		s.navigateMainWindow(s.currentURL)
		return StartResult{Success: true, URL: s.currentURL}
	}
	// Mark as starting before releasing the lock.
	s.starting = true
	s.mu.Unlock()

	// Ensure we reset the starting flag on every path.
	defer func() {
		s.mu.Lock()
		s.starting = false
		s.mu.Unlock()
	}()

	// 1. Re-confirm the executable still exists.
	executable, err := findDSHExecutable()
	if err != nil {
		slog.Error("StartDSH: dsh not found", "error", err)
		return StartResult{Success: false, Error: "DSH_NOT_FOUND: " + err.Error()}
	}
	s.mu.Lock()
	s.executable = executable
	s.installed = true
	s.mu.Unlock()

	// 2. Re-probe in case someone started dsh web in a terminal since we
	//    last checked. If it is up now, do not start a second process.
	if s.probeFn(DefaultDSHURL) {
		s.mu.Lock()
		s.running = true
		s.currentURL = DefaultDSHURL
		s.mu.Unlock()
		slog.Info("DSH already running; navigating without starting a new process")
		s.navigateMainWindow(DefaultDSHURL)
		return StartResult{Success: true, URL: DefaultDSHURL}
	}

	// 3. Launch dsh web and wait for it to become ready.
	readyURL, err := launchDSHWebFn(s, executable)
	if err != nil {
		slog.Error("DSH startup failed", "error", err)
		return StartResult{Success: false, Error: err.Error()}
	}

	s.mu.Lock()
	s.running = true
	s.currentURL = readyURL
	s.mu.Unlock()
	slog.Info("DSH ready", "url", readyURL)

	// 4. Navigate the main window to the DSH URL.
	s.navigateMainWindow(readyURL)
	return StartResult{Success: true, URL: readyURL}
}

// launchDSHWeb starts the dsh web process, captures its output, and waits
// until the web service is reachable (or the process exits / times out).
//
// It is a method so tests can replace it via launchDSHWebFn.
func (s *DSHService) launchDSHWeb(executable string) (string, error) {
	// Build the command.
	cmd := exec.Command(executable, "web")
	configureDSHProcess(cmd, executable)

	// Capture stdout/stderr into a thread-safe buffer. Both streams are
	// consumed by goroutines so the pipe never blocks dsh.
	s.logBuffer.Reset()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("无法创建 stdout 管道: %v", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return "", fmt.Errorf("无法创建 stderr 管道: %v", err)
	}

	// Start the process.
	slog.Info("starting dsh web", "executable", executable)
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("启动 dsh web 失败: %v", err)
	}
	pid := cmd.Process.Pid
	slog.Info("dsh process started", "pid", pid)

	// Record the owned process (so app exit can clean it up).
	s.mu.Lock()
	s.ownedProcess = cmd
	s.mu.Unlock()

	// Drain stdout/stderr in background so dsh never blocks.
	urlReader := &dshURLReader{}
	urlChan := make(chan string, 1)
	go drainAndScan(stdout, s.logBuffer, urlReader, urlChan)
	go drainAndScan(stderr, s.logBuffer, urlReader, urlChan)

	// Wait for the process to exit in exactly one goroutine.
	exitCh := make(chan error, 1)
	go func() {
		exitCh <- cmd.Wait()
	}()

	// Wait for the web service to become ready.
	return s.waitForDSHReady(urlChan, exitCh)
}

// waitForDSHReady polls the DSH web endpoint until it responds, the
// process exits, or the timeout elapses. It also watches the URL channel
// for a validated URL parsed from dsh output.
func (s *DSHService) waitForDSHReady(urlChan <-chan string, exitCh <-chan error) (string, error) {
	deadline := time.Now().Add(s.readyTimeout)

	detectedURL := ""
	lastProbeURL := ""

	for time.Now().Before(deadline) {
		// 1. Did the process exit?
		select {
		case err := <-exitCh:
			return "", s.startupFailure(err)
		default:
		}

		// 2. Any URL emitted by dsh?
		select {
		case u := <-urlChan:
			if u != "" && detectedURL == "" {
				detectedURL = u
				slog.Info("detected URL from dsh output", "url", u)
			}
		default:
		}

		// 3. Probe the best-known URL.
		probeURL := DefaultDSHURL
		if detectedURL != "" {
			probeURL = detectedURL
		}
		if probeURL != lastProbeURL {
			slog.Debug("probing DSH", "url", probeURL)
			lastProbeURL = probeURL
		}
		if s.probeFn(probeURL) {
			slog.Info("DSH ready")
			return probeURL, nil
		}

		// 4. Wait a little before the next poll.
		select {
		case <-time.After(startPollInterval):
		case err := <-exitCh:
			// Process exited during the sleep.
			return "", s.startupFailure(err)
		case u := <-urlChan:
			if u != "" && detectedURL == "" {
				detectedURL = u
				slog.Info("detected URL from dsh output", "url", u)
			}
		}
	}

	return "", fmt.Errorf("启动 DSH Web 超时（%s 内未就绪），请检查 dsh web 是否正常", s.readyTimeout)
}

// startupFailure builds a readable error for the case where the dsh
// process exited before the web service became ready.
func (s *DSHService) startupFailure(err error) error {
	code := processExitCode(err)
	lines := s.logBuffer.LastLines(30)
	detail := ""
	if len(lines) > 0 {
		detail = "\n\n最近输出:\n" + strings.Join(lines, "\n")
	}
	if err != nil {
		return fmt.Errorf("dsh web 进程在 Web 服务启动前退出 (exit code %d): %v%s", code, err, detail)
	}
	return fmt.Errorf("dsh web 进程在 Web 服务启动前退出 (exit code 0)%s", detail)
}

// navigateMainWindow points the main WebView at the DSH URL. If the window
// has not been created yet this is a no-op; RefreshStatus/StartDSH call it
// only after the window exists.
func (s *DSHService) navigateMainWindow(url string) {
	w := s.mainWindowRef()
	if w == nil {
		slog.Debug("main window not ready; skipping navigation", "url", url)
		return
	}
	slog.Info("navigating main window", "url", url)
	// SetURL is synchronous and safe to call from any goroutine (it
	// dispatches to the UI thread internally).
	w.SetURL(url)
}

// terminateOwnedProcess stops the dsh process this app launched (if any).
// It is a no-op when the app did not start dsh (ownedProcess == nil), so
// an externally-started dsh is never touched.
func (s *DSHService) terminateOwnedProcess() {
	s.mu.Lock()
	cmd := s.ownedProcess
	s.ownedProcess = nil
	s.running = false
	s.mu.Unlock()

	if cmd == nil || cmd.Process == nil {
		slog.Info("no owned dsh process to terminate")
		return
	}
	pid := cmd.Process.Pid
	slog.Info("terminating owned dsh process", "pid", pid)
	if err := terminateOwnedProcessTree(pid); err != nil {
		slog.Error("failed to terminate owned dsh process", "pid", pid, "error", err)
		// Fall back to a direct kill of the saved PID.
		_ = terminateProcessDirect(pid)
	}
}

// ServiceShutdown performs cleanup when the application is about to exit.
// Only processes started by this app are terminated.
//
// The name is part of the Wails service lifecycle (like ServiceStartup):
// it is excluded from frontend bindings by the binding generator, so it is
// never exposed to the frontend.
func (s *DSHService) ServiceShutdown() {
	s.terminateOwnedProcess()
}

// drainAndScan reads from an io.Reader, appends to the SafeBuffer and
// watches for a validated DSH URL, which is sent to urlChan (at most once).
func drainAndScan(r io.Reader, buf *SafeBuffer, reader *dshURLReader, urlChan chan<- string) {
	chunk := make([]byte, 4096)
	sent := false
	for {
		n, err := r.Read(chunk)
		if n > 0 {
			text := string(chunk[:n])
			_, _ = buf.Write([]byte(text))
			if !sent {
				if u := reader.Feed(text); u != "" {
					select {
					case urlChan <- u:
						sent = true
					default:
					}
				}
			}
		}
		if err != nil {
			return
		}
	}
}

// launchDSHWebFn is the seam used by tests to replace launchDSHWeb. It
// keeps the state machine testable without a real dsh binary.
var launchDSHWebFn = (*DSHService).launchDSHWeb
