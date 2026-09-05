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
	// startReadyTimeout is how long StartDSH waits for the dsh web server
	// to become reachable before returning a timeout to the frontend.
	//
	// The budget is generous on purpose: on Windows the first launch of a
	// node-based CLI after a boot can take tens of seconds ( Defender
	// scans + cold file cache), while later launches start in ~1s. When
	// this timeout fires the dsh process is NOT killed — a background
	// monitor keeps waiting and auto-navigates once the service is up.
	startReadyTimeout = 60 * time.Second

	// startPollInterval is how often we probe while waiting for readiness.
	startPollInterval = 250 * time.Millisecond

	// logBufferMaxLines caps how much dsh output we keep in memory.
	logBufferMaxLines = 200

	// bareOriginGraceTimeout is how long the bare origin URL must keep
	// answering without a 401 before the readiness loop trusts it as a
	// tokenless (old dsh) endpoint. dsh web's HTTP server listens before
	// its auth plugin mounts, so a short success streak during boot is not
	// trustworthy.
	bareOriginGraceTimeout = 15 * time.Second
)

// DSHStatus is the JSON status pushed to the frontend.
type DSHStatus struct {
	Installed     bool   `json:"installed"`
	Running       bool   `json:"running"`
	Starting      bool   `json:"starting"`
	Executable    string `json:"executable"`
	URL           string `json:"url"`
	Message       string `json:"message"`
	LaunchCommand string `json:"launchCommand"`
}

// StartResult is returned by StartDSH.
type StartResult struct {
	Success bool   `json:"success"`
	URL     string `json:"url"`
	Error   string `json:"error"`
}

// dshProcessResult is the monitor's final verdict for a launched process:
// either the ready URL (err == nil) or the reason it failed.
type dshProcessResult struct {
	url string
	err error
}

// dshProcess bundles a launched dsh web process with the plumbing used to
// wait for its readiness.
//
// A single monitor goroutine (see monitorDSHProcess) owns the readiness
// logic, so repeated StartDSH calls (e.g. the user clicking retry while the
// first launch is still booting) re-attach to the same process instead of
// spawning a second one.
type dshProcess struct {
	cmd *exec.Cmd

	// urlCh carries a URL parsed from dsh output (at most one value).
	urlCh chan string
	// exitCh carries the cmd.Wait() result (exactly one value).
	exitCh chan error
	// finished is closed by the monitor goroutine when it is done, i.e.
	// when the process became ready or exited.
	finished chan struct{}

	// result is the monitor's final verdict. It is written once, before
	// finished is closed; reading it after finished has closed is
	// race-free without further locking.
	result dshProcessResult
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

	// authLocked records that a dsh web endpoint is reachable but answered
	// 401: it is running with browser auth and this app does not know its
	// launch token, so the WebView must not navigate to it. StartDSH takes
	// such an instance over by terminating and relaunching it.
	authLocked bool

	// sawAuthChallenge records that a dsh web endpoint answered 401 with
	// its fixed auth message at least once. Once set, the readiness logic
	// stops accepting the bare origin URL: dsh web's HTTP server starts
	// listening BEFORE its auth plugin mounts, so a bare-URL success during
	// boot is not trustworthy and the tokenized URL from dsh's output must
	// be awaited instead.
	sawAuthChallenge bool

	// owned is the dsh process this app started (nil when dsh was already
	// running before the app launched, or when not started yet). It stays
	// set after a successful start so app exit still cleans the process
	// up; only the monitor's failure path and terminateOwnedProcess clear
	// it.
	owned *dshProcess

	mainWindow *application.WebviewWindow

	logBuffer *SafeBuffer

	// readyTimeout is how long StartDSH waits for the web server. It
	// defaults to startReadyTimeout and is overridable in tests.
	readyTimeout time.Duration

	// bareOriginGrace is how long the bare origin URL must keep answering
	// without a 401 before the readiness loop accepts it without a launch
	// token (old dsh builds without browser auth). It defaults to
	// bareOriginGraceTimeout and is overridable in tests.
	bareOriginGrace time.Duration

	// probeFn is the HTTP probe used by the readiness logic. It defaults
	// to probeDSHWebDetailed and is overridable in tests so the state
	// machine can be exercised without touching real ports.
	probeFn func(url string) probeResult

	// settings is the shared settings store (nil in tests → defaults).
	// It provides the configured launch command.
	settings *SettingsStore
}

// NewDSHService creates the service. settings may be nil, in which case
// the default launch command is used (tests rely on this).
func NewDSHService(settings *SettingsStore) *DSHService {
	return &DSHService{
		settings:     settings,
		currentURL:   DefaultDSHURL,
		logBuffer:    NewSafeBuffer(logBufferMaxLines),
		readyTimeout:     startReadyTimeout,
		bareOriginGrace:  bareOriginGraceTimeout,
		probeFn:          probeDSHWebDetailed,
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

// launchCommand returns the configured launch command, defaulting to
// defaultLaunchCommand when no settings store is configured.
func (s *DSHService) launchCommand() string {
	if s.settings == nil {
		return defaultLaunchCommand
	}
	return s.settings.LaunchCommand()
}

// defaultProbeURL derives the URL the configured launch command is
// expected to serve on: a --port flag in the command overrides the
// default, keeping "already running" detection correct for custom ports.
func (s *DSHService) defaultProbeURL() string {
	return probeURLFromCommand(s.launchCommand())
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
	case s.authLocked:
		msg = "DSH Web 已在运行，但缺少访问令牌，即将重启以接管服务"
	default:
		msg = "DSH Web 尚未运行"
	}
	return DSHStatus{
		Installed:     s.installed,
		Running:       s.running,
		Starting:      s.starting,
		Executable:    s.executable,
		URL:           s.currentURL,
		Message:       msg,
		LaunchCommand: s.launchCommand(),
	}
}

// RefreshStatus re-runs the full detection sequence:
//  1. find dsh executable
//  2. probe DSH URL
//
// If a refresh discovers a usable DSH web server, it navigates the main
// window to the DSH URL. An endpoint that answers 401 (dsh web running
// with browser auth but no known launch token) is reported as NOT running
// so the caller's next StartDSH takes the instance over instead of
// navigating the WebView into the authentication error page.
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

	// 2. Probe the web service (URL derived from the launch command).
	url := s.defaultProbeURL()
	probe := s.probeWithNote(url)

	// A tokenized URL remembered from an earlier start in this session may
	// still authenticate against the running dsh process.
	s.mu.Lock()
	knownURL := s.currentURL
	s.mu.Unlock()
	knownURLUsable := urlHasToken(knownURL) && probeURLAuthorized(s.probeFn, knownURL)

	running := probe.reachable && (!probe.unauthorized || knownURLUsable)
	authLocked := probe.reachable && probe.unauthorized && !knownURLUsable

	// Navigate to the bare origin only when it needs no launch token;
	// otherwise the WebView would land on dsh's authentication error page.
	navigateURL := ""
	switch {
	case running && !probe.unauthorized:
		navigateURL = url
	case running:
		navigateURL = knownURL
	}

	s.mu.Lock()
	s.installed = installed
	if installed {
		s.executable = executable
	} else {
		s.executable = ""
		s.logBuffer.Reset()
	}
	s.running = running
	s.authLocked = authLocked
	// Keep the tokenized currentURL when the service is usable only through
	// it; otherwise remember the plain probe URL.
	if !running || !probe.unauthorized {
		s.currentURL = url
	}
	st := s.statusLocked()
	s.mu.Unlock()

	if installed {
		slog.Info("DSH executable detected", "path", executable)
	} else {
		slog.Info("DSH executable not detected")
	}
	if authLocked {
		slog.Info("DSH endpoint reachable but requires the launch token", "url", url)
	} else if running {
		slog.Info("DSH endpoint reachable", "url", url)
	} else {
		slog.Info("DSH endpoint not reachable", "url", url)
	}

	// If the web service is already up, jump straight to it.
	if navigateURL != "" {
		s.navigateMainWindow(navigateURL)
	}
	return st
}

// probeURLAuthorized reports whether the probe of url succeeds without the
// launch-token challenge, i.e. the WebView could load it directly.
func probeURLAuthorized(probeFn func(url string) probeResult, url string) bool {
	probe := probeFn(url)
	return probe.reachable && !probe.unauthorized
}

// probeWithNote probes the URL and records dsh web's 401 auth challenge
// when it is observed, so later readiness decisions can require the
// tokenized URL.
func (s *DSHService) probeWithNote(url string) probeResult {
	probe := s.probeFn(url)
	if probe.dshUnauthorized {
		s.noteAuthChallenge()
	}
	return probe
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
	s.authLocked = false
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
	//    last checked. A reachable endpoint that answers 401 with dsh's
	//    auth message is a dsh web process whose random launch token this
	//    app does not know: navigate to it only if a remembered tokenized
	//    URL still authenticates, otherwise take the instance over by
	//    terminating it and relaunching below so the fresh tokenized URL
	//    can be read from its output.
	probeURL := s.defaultProbeURL()
	if probe := s.probeWithNote(probeURL); probe.reachable {
		if !probe.unauthorized {
			s.mu.Lock()
			s.running = true
			s.currentURL = probeURL
			s.mu.Unlock()
			slog.Info("DSH already running; navigating without starting a new process")
			s.navigateMainWindow(probeURL)
			return StartResult{Success: true, URL: probeURL}
		}
		s.mu.Lock()
		knownURL := s.currentURL
		s.mu.Unlock()
		if urlHasToken(knownURL) && probeURLAuthorized(s.probeFn, knownURL) {
			s.mu.Lock()
			s.running = true
			s.currentURL = knownURL
			s.mu.Unlock()
			slog.Info("DSH already running; navigating with the remembered tokenized URL", "url", knownURL)
			s.navigateMainWindow(knownURL)
			return StartResult{Success: true, URL: knownURL}
		}
		// Only a 401 carrying dsh web's fixed auth message proves the
		// listener really is dsh web; anything else sharing the port must
		// never be terminated.
		if !probe.dshUnauthorized {
			return StartResult{Success: false, Error: fmt.Sprintf(
				"端口 %s 已被其他程序占用（不是 dsh web），请释放该端口后重试", strings.TrimPrefix(probeURL, "http://"))}
		}
		if err := s.takeOverRunningDSH(probeURL); err != nil {
			slog.Error("DSH takeover failed", "error", err)
			return StartResult{Success: false, Error: err.Error()}
		}
		slog.Info("DSH takeover complete; launching a fresh dsh web to capture its launch token")
	}

	// 3. Re-attach to a process we already launched and that is still
	//    booting; never launch a second dsh while the first is alive
	//    (e.g. the user clicking retry right after a slow first attempt).
	proc := s.aliveOwnedProcess()
	if proc != nil {
		slog.Info("previously launched dsh still starting; waiting for it instead of launching another process")
	} else {
		var err error
		proc, err = launchDSHWebFn(s)
		if err != nil {
			slog.Error("DSH startup failed", "error", err)
			return StartResult{Success: false, Error: err.Error()}
		}
		// Record ownership here (again) rather than only inside
		// launchDSHWeb so that test stubs of launchDSHWebFn keep the
		// re-attach logic working. Writing the same proc twice is
		// harmless.
		s.mu.Lock()
		s.owned = proc
		s.mu.Unlock()
	}

	// 4. Wait for readiness, bounded by readyTimeout. On timeout the dsh
	//    process keeps running and its monitor goroutine keeps polling;
	//    once the service finally comes up the monitor flips the state to
	//    running and navigates the main window, so the UI recovers by
	//    itself even if the user does not click retry.
	select {
	case <-proc.finished:
		res := proc.result
		if res.err != nil {
			slog.Error("DSH startup failed", "error", res.err)
			return StartResult{Success: false, Error: res.err.Error()}
		}
		s.mu.Lock()
		wasRunning := s.running
		s.running = true
		s.authLocked = false
		s.currentURL = res.url
		s.mu.Unlock()
		// The monitor usually navigated already; only navigate when we
		// are the one flipping running to true (same check-and-set as
		// the monitor, under the same mutex).
		if !wasRunning {
			s.navigateMainWindow(res.url)
		}
		return StartResult{Success: true, URL: res.url}

	case <-time.After(s.readyTimeout):
		return StartResult{Success: false, Error: fmt.Sprintf(
			"启动 DSH Web 超时（已等待 %s 仍未就绪）。进程仍在后台启动中，就绪后将自动进入界面；也可点击重试。",
			s.readyTimeout)}
	}
}

// launchDSHWeb starts the DSH web process using the configured launch
// command (settings → "dsh web" by default), captures its output, records
// it as the owned process and starts the readiness monitor goroutine. It
// does NOT wait for readiness — waiting (with a timeout, and re-attaching
// on retry) is StartDSH's job.
//
// It is a method so tests can replace it via launchDSHWebFn.
func (s *DSHService) launchDSHWeb() (*dshProcess, error) {
	// 1. Parse the configured launch command into program + args.
	tokens, err := parseCommandLine(s.launchCommand())
	if err != nil {
		return nil, fmt.Errorf("启动命令无效 (%q): %w", s.launchCommand(), err)
	}
	program, args := tokens[0], tokens[1:]

	// 2. Resolve the program to an executable path. Path-like values are
	//    used as-is; bare names go through the detection chain so .cmd
	//    shims and DSH_PATH keep working.
	resolved, err := resolveLaunchProgram(program)
	if err != nil {
		return nil, fmt.Errorf("无法解析启动命令: %w", err)
	}

	// 3. Build the command.
	cmd := exec.Command(resolved)
	configureDSHProcess(cmd, resolved, args)

	// Capture stdout/stderr into a thread-safe buffer. Both streams are
	// consumed by goroutines so the pipe never blocks dsh.
	s.logBuffer.Reset()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("无法创建 stdout 管道: %v", err)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, fmt.Errorf("无法创建 stderr 管道: %v", err)
	}

	// Start the process.
	slog.Info("starting dsh web", "executable", resolved, "args", args)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动 dsh web 失败: %v", err)
	}
	pid := cmd.Process.Pid
	slog.Info("dsh process started", "pid", pid)

	// Platform-specific post-start hook (e.g. Job Object registration on Windows).
	_ = postStartDSHProcess(cmd)

	proc := &dshProcess{
		cmd:      cmd,
		urlCh:    make(chan string, 1),
		exitCh:   make(chan error, 1),
		finished: make(chan struct{}),
	}

	// Record the owned process (so app exit can clean it up).
	s.mu.Lock()
	s.owned = proc
	s.mu.Unlock()

	// Drain stdout/stderr in background so dsh never blocks.
	urlReader := &dshURLReader{}
	go drainAndScan(stdout, s.logBuffer, urlReader, proc.urlCh)
	go drainAndScan(stderr, s.logBuffer, urlReader, proc.urlCh)

	// Wait for the process to exit in exactly one goroutine.
	go func() {
		proc.exitCh <- cmd.Wait()
	}()

	// The monitor owns the readiness logic and outlives StartDSH's
	// timeout, which is what makes auto-recovery after a slow start
	// possible.
	go s.monitorDSHProcess(proc)
	return proc, nil
}

// monitorDSHProcess waits until the process is ready or exits, applies the
// outcome to the service state and closes proc.finished. On success it also
// navigates the main window, so a UI left on the error page after a
// StartDSH timeout recovers by itself once the service finally comes up.
func (s *DSHService) monitorDSHProcess(proc *dshProcess) {
	url, err := s.awaitDSHReady(proc)
	proc.result = dshProcessResult{url: url, err: err}

	navigate := false
	s.mu.Lock()
	stale := s.owned != proc
	if !stale {
		if err == nil {
			wasRunning := s.running
			s.running = true
			s.authLocked = false
			s.currentURL = url
			navigate = !wasRunning
		} else {
			// The process is gone; forget it so the next StartDSH
			// may launch a fresh one.
			s.owned = nil
		}
	}
	s.mu.Unlock()

	switch {
	case stale:
		slog.Debug("dsh monitor result ignored (process no longer owned)", "error", err)
	case err != nil:
		slog.Error("dsh web exited before the service became ready", "error", err)
	default:
		slog.Info("DSH ready", "url", url)
		if navigate {
			s.navigateMainWindow(url)
		}
	}

	close(proc.finished)
}

// awaitDSHReady polls the DSH web endpoint (and watches dsh's output for a
// URL) until the service responds or the process exits. It has no deadline:
// the bounded wait lives in StartDSH, while the monitor keeps this loop
// running in the background after a StartDSH timeout.
//
// Readiness rules, in order of trustworthiness:
//  1. a tokenized URL parsed from dsh's output that answers without a 401 —
//     always ready (dsh >= 0.1.2-rc.1);
//  2. a tokenless URL parsed from dsh's output that answers without a 401,
//     provided no auth challenge was ever observed — an old dsh without
//     browser auth;
//  3. the bare origin URL answering without a 401 for a full grace period,
//     provided no auth challenge was ever observed.
//
// Once dsh's 401 auth challenge has been seen (sawAuthChallenge), rules 2
// and 3 are disabled: the server listens before its auth plugin mounts, so
// a bare-URL success during boot would navigate the WebView straight into
// the authentication error page. In that case only the tokenized URL counts.
func (s *DSHService) awaitDSHReady(proc *dshProcess) (string, error) {
	detectedURL := ""
	bareOKSince := time.Time{}

	for {
		// 1. Did the process exit?
		select {
		case err := <-proc.exitCh:
			return "", s.startupFailure(err)
		default:
		}

		// 2. Any URL emitted by dsh?
		select {
		case u := <-proc.urlCh:
			if u != "" && detectedURL == "" {
				detectedURL = u
				slog.Info("detected URL from dsh output", "url", u)
			}
		default:
		}

		// 3a. The tokenized URL from dsh's output is the preferred endpoint.
		if detectedURL != "" && urlHasToken(detectedURL) {
			if probe := s.probeWithNote(detectedURL); probe.reachable && !probe.unauthorized {
				slog.Info("DSH endpoint responding", "url", detectedURL)
				return detectedURL, nil
			}
		}

		// 3b. A tokenless URL printed by dsh means this build serves the
		//     bare origin without browser auth.
		if detectedURL != "" && !urlHasToken(detectedURL) && !s.hasSeenAuthChallenge() {
			if probe := s.probeWithNote(detectedURL); probe.reachable && !probe.unauthorized {
				slog.Info("DSH endpoint responding", "url", detectedURL)
				return detectedURL, nil
			}
		}

		// 3c. The bare origin URL, trusted only when no auth challenge was
		//     ever observed and it keeps answering for a full grace period.
		if !s.hasSeenAuthChallenge() {
			if probe := s.probeWithNote(s.defaultProbeURL()); probe.reachable && !probe.unauthorized {
				if bareOKSince.IsZero() {
					bareOKSince = time.Now()
				} else if time.Since(bareOKSince) >= s.bareOriginGrace {
					probeURL := s.defaultProbeURL()
					slog.Info("DSH endpoint responding", "url", probeURL)
					return probeURL, nil
				}
			} else {
				bareOKSince = time.Time{}
			}
		}

		// 4. Wait a little before the next poll.
		select {
		case <-time.After(startPollInterval):
		case err := <-proc.exitCh:
			// Process exited during the sleep.
			return "", s.startupFailure(err)
		case u := <-proc.urlCh:
			if u != "" && detectedURL == "" {
				detectedURL = u
				slog.Info("detected URL from dsh output", "url", u)
			}
		}
	}
}

// hasSeenAuthChallenge reports whether a dsh web endpoint answered with its
// 401 auth challenge at least once.
func (s *DSHService) hasSeenAuthChallenge() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sawAuthChallenge
}

// noteAuthChallenge records that a probe observed dsh web's 401 auth
// message, which makes the readiness logic require the tokenized URL.
func (s *DSHService) noteAuthChallenge() {
	s.mu.Lock()
	s.sawAuthChallenge = true
	s.mu.Unlock()
}

// aliveOwnedProcess returns the still-booting dsh process this app launched,
// or nil. A process counts as alive while its monitor has not finished —
// i.e. it has neither become ready (running would be true) nor exited. Any
// stale entry is cleared so a fresh launch is allowed.
func (s *DSHService) aliveOwnedProcess() *dshProcess {
	s.mu.Lock()
	defer s.mu.Unlock()
	proc := s.owned
	if proc == nil {
		return nil
	}
	select {
	case <-proc.finished:
		s.owned = nil
		return nil
	default:
		return proc
	}
}

// takeOverRunningDSH terminates the dsh web process listening on the port
// of probeURL whose launch token this app does not know, so StartDSH can
// relaunch dsh web itself and read the fresh tokenized URL from its output.
//
// Safety: the caller must have verified that the endpoint answers 401 with
// dsh web's fixed auth message (probeResult.dshUnauthorized) — that is the
// strongest available proof that the listener really is dsh web before its
// process is terminated. A non-dsh service on the port is never touched.
func (s *DSHService) takeOverRunningDSH(probeURL string) error {
	port, err := portFromURL(probeURL)
	if err != nil {
		return fmt.Errorf("无法解析探测端口 (%q): %w", probeURL, err)
	}
	slog.Info("taking over dsh web without a known launch token", "url", probeURL, "port", port)
	if err := takeOverPortListenerFn(port); err != nil {
		return fmt.Errorf("接管已运行的 dsh web 失败: %w", err)
	}
	return nil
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
// It is a no-op when the app did not start dsh (owned == nil), so an
// externally-started dsh is never touched.
func (s *DSHService) terminateOwnedProcess() {
	s.mu.Lock()
	proc := s.owned
	s.owned = nil
	s.running = false
	s.mu.Unlock()

	if proc == nil || proc.cmd == nil || proc.cmd.Process == nil {
		slog.Info("no owned dsh process to terminate")
		return
	}
	pid := proc.cmd.Process.Pid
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
