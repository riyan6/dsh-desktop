package main

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// neverProbe returns a probeFn that always reports "not running".
func neverProbe() func(string) bool {
	return func(string) bool { return false }
}

func TestDSHStatus_NotInstalled(t *testing.T) {
	s := NewDSHService(nil)
	s.mu.Lock()
	s.installed = false
	s.running = false
	s.starting = false
	s.mu.Unlock()

	st := s.GetStatus()
	if st.Installed {
		t.Error("expected Installed=false")
	}
	if st.Running {
		t.Error("expected Running=false")
	}
	if st.Message != "未检测到 DSH" {
		t.Errorf("Message = %q, want 未检测到 DSH", st.Message)
	}
}

func TestDSHStatus_Stopped(t *testing.T) {
	s := NewDSHService(nil)
	s.mu.Lock()
	s.installed = true
	s.running = false
	s.starting = false
	s.executable = "/fake/dsh"
	s.mu.Unlock()

	st := s.GetStatus()
	if !st.Installed {
		t.Error("expected Installed=true")
	}
	if st.Running {
		t.Error("expected Running=false")
	}
	if st.Executable != "/fake/dsh" {
		t.Errorf("Executable = %q, want /fake/dsh", st.Executable)
	}
}

func TestDSHStatus_Running(t *testing.T) {
	s := NewDSHService(nil)
	s.mu.Lock()
	s.installed = true
	s.running = true
	s.starting = false
	s.currentURL = DefaultDSHURL
	s.mu.Unlock()

	st := s.GetStatus()
	if !st.Running {
		t.Error("expected Running=true")
	}
	if st.URL != DefaultDSHURL {
		t.Errorf("URL = %q, want %q", st.URL, DefaultDSHURL)
	}
}

func TestDSHStatus_Starting(t *testing.T) {
	s := NewDSHService(nil)
	s.mu.Lock()
	s.installed = true
	s.running = false
	s.starting = true
	s.mu.Unlock()

	st := s.GetStatus()
	if !st.Starting {
		t.Error("expected Starting=true")
	}
}

// TestStartDSH_ConcurrentCalls verifies that many concurrent StartDSH
// calls only ever launch one process. We stub launchDSHWeb with a counter.
func TestStartDSH_ConcurrentCalls(t *testing.T) {
	s := NewDSHService(nil)
	s.readyTimeout = 2 * time.Second
	s.probeFn = neverProbe()
	t.Setenv(dshEnvPath, fakeDSHExecutable(t))

	var mu sync.Mutex
	launchCount := 0
	oldLaunch := launchDSHWebFn
	launchDSHWebFn = func(svc *DSHService) (*dshProcess, error) {
		mu.Lock()
		launchCount++
		mu.Unlock()
		proc := newFakeDSHProcess()
		proc.result = dshProcessResult{url: DefaultDSHURL}
		close(proc.finished) // pretend the monitor already succeeded
		return proc, nil
	}
	defer func() { launchDSHWebFn = oldLaunch }()

	var wg sync.WaitGroup
	results := make([]StartResult, 10)
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = s.StartDSH()
		}(i)
	}
	wg.Wait()

	mu.Lock()
	count := launchCount
	mu.Unlock()
	if count != 1 {
		t.Errorf("launchCount = %d, want exactly 1", count)
	}

	// Exactly one result should be success; others may report
	// "already starting".
	successes := 0
	for _, r := range results {
		if r.Success {
			successes++
		}
	}
	if successes != 1 {
		t.Errorf("successful results = %d, want 1", successes)
	}
}

// TestStartDSH_AlreadyRunningDoesNotLaunch verifies that when the web
// service is already reachable, StartDSH does not launch a new process.
func TestStartDSH_AlreadyRunningDoesNotLaunch(t *testing.T) {
	s := NewDSHService(nil)
	s.probeFn = func(url string) bool { return true } // already running
	t.Setenv(dshEnvPath, fakeDSHExecutable(t))

	launched := false
	oldLaunch := launchDSHWebFn
	launchDSHWebFn = func(svc *DSHService) (*dshProcess, error) {
		launched = true
		return newFakeDSHProcess(), nil
	}
	defer func() { launchDSHWebFn = oldLaunch }()

	res := s.StartDSH()
	if !res.Success {
		t.Errorf("StartDSH = %+v, want success", res)
	}
	if launched {
		t.Error("launchDSHWeb called although DSH was already running")
	}
}

// TestStartDSH_TimeoutKeepsProcessAndRetryReattaches verifies the two
// timeout-related behaviours:
//
//  1. a StartDSH timeout returns an error but keeps the still-booting
//     process (it is not killed and not forgotten);
//  2. a retry while that process is still booting re-attaches to it
//     instead of launching a second dsh process.
func TestStartDSH_TimeoutKeepsProcessAndRetryReattaches(t *testing.T) {
	s := NewDSHService(nil)
	s.readyTimeout = 150 * time.Millisecond
	s.probeFn = neverProbe()
	t.Setenv(dshEnvPath, fakeDSHExecutable(t))

	var mu sync.Mutex
	launchCount := 0
	oldLaunch := launchDSHWebFn
	launchDSHWebFn = func(svc *DSHService) (*dshProcess, error) {
		mu.Lock()
		launchCount++
		mu.Unlock()
		// A dsh that never becomes ready within the test's lifetime and
		// never exits: its monitor keeps polling forever.
		return newFakeDSHProcess(), nil
	}
	defer func() { launchDSHWebFn = oldLaunch }()

	res := s.StartDSH()
	if res.Success {
		t.Fatal("expected first StartDSH to time out")
	}
	if !stringsContains(res.Error, "超时") {
		t.Errorf("error = %q, want timeout message", res.Error)
	}

	// Retry immediately, while the first process is still booting.
	res = s.StartDSH()
	if res.Success {
		t.Fatal("expected retry to time out as well")
	}

	mu.Lock()
	defer mu.Unlock()
	if launchCount != 1 {
		t.Errorf("launchCount = %d, want exactly 1 (retry must re-attach, not relaunch)", launchCount)
	}
}

// TestStartDSH_TimeoutAutoRecovers verifies that after a StartDSH timeout
// the background monitor keeps waiting and flips the service to running
// once the endpoint finally responds — even though nobody clicked retry.
func TestStartDSH_TimeoutAutoRecovers(t *testing.T) {
	s := NewDSHService(nil)
	s.readyTimeout = 100 * time.Millisecond
	t.Setenv(dshEnvPath, fakeDSHExecutable(t))

	var probes atomic.Int32
	s.probeFn = func(string) bool {
		// Respond only after a few probes so StartDSH itself times out
		// before the monitor sees readiness.
		return probes.Add(1) > 3
	}

	oldLaunch := launchDSHWebFn
	launchDSHWebFn = func(svc *DSHService) (*dshProcess, error) {
		// Real monitor, fake process: no exit signal ever arrives.
		proc := newFakeDSHProcess()
		go svc.monitorDSHProcess(proc)
		return proc, nil
	}
	defer func() { launchDSHWebFn = oldLaunch }()

	res := s.StartDSH()
	if res.Success {
		t.Fatal("expected StartDSH to time out")
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if s.GetStatus().Running {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("monitor did not flip the service to running after the timeout")
}

// TestDefaultProbeURL_FollowsLaunchCommand verifies that a --port flag in
// the configured launch command changes the URL the service probes.
func TestDefaultProbeURL_FollowsLaunchCommand(t *testing.T) {
	store := newTestSettingsStore(t)
	if _, err := store.Save(Settings{LaunchCommand: "dsh web --port 3000"}); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	s := NewDSHService(store)
	if got := s.defaultProbeURL(); got != "http://127.0.0.1:3000/" {
		t.Errorf("defaultProbeURL = %q, want http://127.0.0.1:3000/", got)
	}
}

// TestStartDSH_AlreadyRunningUsesCommandPort verifies the already-running
// detection probes the URL derived from the launch command, so a DSH
// started on a custom port is recognized instead of double-started.
func TestStartDSH_AlreadyRunningUsesCommandPort(t *testing.T) {
	store := newTestSettingsStore(t)
	if _, err := store.Save(Settings{LaunchCommand: "dsh web --port 3000"}); err != nil {
		t.Fatalf("Save returned error: %v", err)
	}

	s := NewDSHService(store)
	s.probeFn = func(url string) bool { return url == "http://127.0.0.1:3000/" }
	t.Setenv(dshEnvPath, fakeDSHExecutable(t))

	launched := false
	oldLaunch := launchDSHWebFn
	launchDSHWebFn = func(svc *DSHService) (*dshProcess, error) {
		launched = true
		return newFakeDSHProcess(), nil
	}
	defer func() { launchDSHWebFn = oldLaunch }()

	res := s.StartDSH()
	if !res.Success {
		t.Fatalf("StartDSH = %+v, want success", res)
	}
	if res.URL != "http://127.0.0.1:3000/" {
		t.Errorf("URL = %q, want http://127.0.0.1:3000/", res.URL)
	}
	if launched {
		t.Error("launchDSHWeb called although DSH was already running on the custom port")
	}
}

func TestAwaitDSHReady_ProcessExitsImmediately(t *testing.T) {
	s := NewDSHService(nil)
	s.probeFn = neverProbe()

	proc := newFakeDSHProcess()
	// Simulate the dsh process exiting with an error shortly after launch.
	go func() {
		time.Sleep(50 * time.Millisecond)
		proc.exitCh <- &execExitError{}
	}()

	done := make(chan struct{})
	var err error
	go func() {
		_, err = s.awaitDSHReady(proc)
		close(done)
	}()

	select {
	case <-done:
		if err == nil {
			t.Error("expected process-exit error")
		}
		if !stringsContains(err.Error(), "退出") {
			t.Errorf("error = %q, want exit message", err.Error())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("awaitDSHReady did not detect process exit")
	}
}

func TestAwaitDSHReady_DetectsURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	s := NewDSHService(nil)
	s.probeFn = func(url string) bool { return url == srv.URL }

	proc := newFakeDSHProcess()
	go func() {
		time.Sleep(100 * time.Millisecond)
		proc.urlCh <- srv.URL
	}()

	url, err := s.awaitDSHReady(proc)
	if err != nil {
		t.Fatalf("awaitDSHReady returned error: %v", err)
	}
	if url != srv.URL {
		t.Errorf("url = %q, want %q", url, srv.URL)
	}
}
