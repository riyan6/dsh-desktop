//go:build windows

package main

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// configureDSHProcess prepares the exec.Cmd for launching dsh on Windows.
//
// Requirements:
//   - .exe binaries run directly.
//   - .cmd / .bat wrappers must be launched through cmd.exe so that
//     Windows batch shims (npm-style .cmd files) work correctly.
//   - No console window may appear, so the child process is created with
//     CREATE_NO_WINDOW.
func configureDSHProcess(cmd *exec.Cmd, executable string, args []string) {
	lower := strings.ToLower(executable)
	if strings.HasSuffix(lower, ".cmd") || strings.HasSuffix(lower, ".bat") {
		// cmd.exe /c dsh.cmd <args...>
		comspec := os.Getenv("COMSPEC")
		if comspec == "" {
			if path, err := exec.LookPath("cmd.exe"); err == nil {
				comspec = path
			} else {
				systemRoot := os.Getenv("SystemRoot")
				if systemRoot == "" {
					systemRoot = `C:\Windows`
				}
				comspec = filepath.Join(systemRoot, "System32", "cmd.exe")
			}
		}
		cmd.Path = comspec
		cmd.Args = append([]string{comspec, "/c", executable}, args...)
	} else {
		cmd.Args = append([]string{executable}, args...)
	}

	// Ensure executable's directory is in PATH for dependent runtimes (e.g. node)
	exeDir := filepath.Dir(executable)
	if exeDir != "" && exeDir != "." {
		currentPath := os.Getenv("PATH")
		if !strings.Contains(strings.ToLower(currentPath), strings.ToLower(exeDir)) {
			newPath := exeDir + string(os.PathListSeparator) + currentPath
			env := os.Environ()
			pathSet := false
			for i, e := range env {
				if strings.HasPrefix(strings.ToUpper(e), "PATH=") {
					env[i] = "PATH=" + newPath
					pathSet = true
					break
				}
			}
			if !pathSet {
				env = append(env, "PATH="+newPath)
			}
			cmd.Env = env
		}
	}

	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | 0x08000000, // CREATE_NO_WINDOW
	}
}

var (
	kernel32DLL                 = windows.NewLazySystemDLL("kernel32.dll")
	procSetInformationJobObject = kernel32DLL.NewProc("SetInformationJobObject")

	jobMu     sync.Mutex
	dshJobObj windows.Handle
)

// ensureJobObject creates and configures a Windows Job Object with KILL_ON_JOB_CLOSE.
// Any process assigned to this job will be unconditionally terminated by the Windows
// kernel when the parent process exits or when the job handle is closed.
func ensureJobObject() (windows.Handle, error) {
	jobMu.Lock()
	defer jobMu.Unlock()

	if dshJobObj != 0 {
		return dshJobObj, nil
	}

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("CreateJobObject failed: %w", err)
	}

	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{
			LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE,
		},
	}

	ret, _, callErr := procSetInformationJobObject.Call(
		uintptr(job),
		uintptr(windows.JobObjectExtendedLimitInformation),
		uintptr(unsafe.Pointer(&info)),
		uintptr(unsafe.Sizeof(info)),
	)
	if ret == 0 {
		_ = windows.CloseHandle(job)
		return 0, fmt.Errorf("SetInformationJobObject failed: %v", callErr)
	}

	dshJobObj = job
	return dshJobObj, nil
}

// postStartDSHProcess assigns the newly spawned child process to the Windows Job Object.
func postStartDSHProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}

	job, err := ensureJobObject()
	if err != nil {
		slog.Warn("failed to initialize Windows Job Object", "error", err)
		return err
	}

	hProc, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false,
		uint32(cmd.Process.Pid),
	)
	if err != nil {
		slog.Warn("OpenProcess for Job Object failed", "pid", cmd.Process.Pid, "error", err)
		return err
	}
	defer windows.CloseHandle(hProc)

	if err := windows.AssignProcessToJobObject(job, hProc); err != nil {
		slog.Warn("AssignProcessToJobObject failed", "pid", cmd.Process.Pid, "error", err)
		return err
	}

	slog.Info("assigned dsh process to Windows Job Object", "pid", cmd.Process.Pid)
	return nil
}

// terminateOwnedProcessTree kills the process tree rooted at the given PID
// on Windows. Only the saved PID (which the app itself launched) is used;
// never an image name.
func terminateOwnedProcessTree(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}

	// 1. Terminate Job Object if present, instantly terminating all child processes.
	jobMu.Lock()
	if dshJobObj != 0 {
		_ = windows.TerminateJobObject(dshJobObj, 1)
		_ = windows.CloseHandle(dshJobObj)
		dshJobObj = 0
	}
	jobMu.Unlock()

	// 2. Also run taskkill /PID <pid> /T /F to guarantee tree kill.
	// CREATE_NO_WINDOW prevents a console flash while taskkill runs.
	cmd := exec.Command("taskkill", "/PID", fmt.Sprintf("%d", pid), "/T", "/F")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	out, err := cmd.CombinedOutput()
	if err != nil {
		slog.Debug("taskkill result", "output", strings.TrimSpace(string(out)), "error", err)
	}
	return nil
}

// terminateProcessDirect forcibly terminates a single process by PID.
func terminateProcessDirect(pid int) error {
	if pid <= 0 {
		return fmt.Errorf("invalid pid %d", pid)
	}
	handle, err := syscall.OpenProcess(syscall.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return fmt.Errorf("OpenProcess failed: %w", err)
	}
	defer syscall.CloseHandle(handle)
	err = syscall.TerminateProcess(handle, 1)
	if err != nil {
		return fmt.Errorf("TerminateProcess failed: %w", err)
	}
	return nil
}

// processExitCode extracts the exit code from a process wait status on
// Windows. The wait status from cmd.Wait() carries the exit code directly.
func processExitCode(err error) int {
	if err == nil {
		return 0
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		if ws, ok := exitErr.Sys().(syscall.WaitStatus); ok {
			return int(ws.ExitCode)
		}
	}
	return -1
}
