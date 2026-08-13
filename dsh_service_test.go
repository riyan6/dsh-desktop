package main

import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// neverProbe returns a probeFn that always reports "not running".
func neverProbe() func(string) bool {
	return func(string) bool { return false }
}

func TestDSHStatus_NotInstalled(t *testing.T) {
	s := NewDSHService()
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
	s := NewDSHService()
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
		t.Errorf("Executable = %q", st.Executable)
	}
}

func TestDSHStatus_Running(t *testing.T) {
	s := NewDSHService()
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
		t.Errorf("URL = %q", st.URL)
	}
}

func TestDSHStatus_Starting(t *testing.T) {
	s := NewDSHService()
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
	s := NewDSHService()
	s.readyTimeout = 2 * time.Second
	s.probeFn = neverProbe()

	var mu sync.Mutex
	launchCount := 0
	oldLaunch := launchDSHWebFn
	launchDSHWebFn = func(svc *DSHService, exe string) (string, error) {
		mu.Lock()
		launchCount++
		mu.Unlock()
		return DefaultDSHURL, nil
	}
	defer func() { launchDSHWebFn = oldLaunch }()

	s.mu.Lock()
	s.installed = true
	s.executable = "/fake/dsh"
	s.mu.Unlock()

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
	s := NewDSHService()
	s.probeFn = func(url string) bool { return true } // already running

	launched := false
	oldLaunch := launchDSHWebFn
	launchDSHWebFn = func(svc *DSHService, exe string) (string, error) {
		launched = true
		return "", nil
	}
	defer func() { launchDSHWebFn = oldLaunch }()

	s.mu.Lock()
	s.installed = true
	s.executable = "/fake/dsh"
	s.mu.Unlock()

	res := s.StartDSH()
	if !res.Success {
		t.Errorf("StartDSH = %+v, want success", res)
	}
	if launched {
		t.Error("launchDSHWeb called although DSH was already running")
	}
}

func TestWaitForDSHReady_Timeout(t *testing.T) {
	s := NewDSHService()
	s.readyTimeout = 500 * time.Millisecond
	s.probeFn = neverProbe()

	exitCh := make(chan error, 1)
	urlCh := make(chan string)

	done := make(chan struct{})
	var err error
	go func() {
		_, err = s.waitForDSHReady(urlCh, exitCh)
		close(done)
	}()

	select {
	case <-done:
		if err == nil {
			t.Error("expected timeout error")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("waitForDSHReady did not time out")
	}
}

func TestWaitForDSHReady_ProcessExitsImmediately(t *testing.T) {
	s := NewDSHService()
	s.readyTimeout = 5 * time.Second
	s.probeFn = neverProbe()

	exitCh := make(chan error, 1)
	urlCh := make(chan string)

	// Simulate the dsh process exiting immediately with an error.
	go func() {
		time.Sleep(50 * time.Millisecond)
		exitCh <- &execExitError{}
	}()

	done := make(chan struct{})
	var err error
	go func() {
		_, err = s.waitForDSHReady(urlCh, exitCh)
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
		t.Fatal("waitForDSHReady did not detect process exit")
	}
}

func TestWaitForDSHReady_DetectsURL(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()

	s := NewDSHService()
	s.readyTimeout = 5 * time.Second
	s.probeFn = func(url string) bool { return url == srv.URL }

	exitCh := make(chan error, 1)
	urlCh := make(chan string, 1)
	go func() {
		time.Sleep(100 * time.Millisecond)
		urlCh <- srv.URL
	}()

	url, err := s.waitForDSHReady(urlCh, exitCh)
	if err != nil {
		t.Fatalf("waitForDSHReady returned error: %v", err)
	}
	if url != srv.URL {
		t.Errorf("url = %q, want %q", url, srv.URL)
	}
}
