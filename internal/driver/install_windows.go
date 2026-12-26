//go:build windows

package driver

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// shellExecuteInfo mirrors SHELLEXECUTEINFOW (shellapi.h).
type shellExecuteInfo struct {
	cbSize         uint32
	fMask          uint32
	hwnd           windows.Handle
	lpVerb         *uint16
	lpFile         *uint16
	lpParameters   *uint16
	lpDirectory    *uint16
	nShow          int32
	hInstApp       windows.Handle
	lpIDList       uintptr
	lpClass        *uint16
	hkeyClass      windows.Handle
	dwHotKey       uint32
	hIconOrMonitor windows.Handle
	hProcess       windows.Handle
}

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
	swHide                = 0
	errorCancelled        = syscall.Errno(1223)
)

var (
	shell32             = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteExW = shell32.NewProc("ShellExecuteExW")
)

// runElevated starts file with the "runas" verb (UAC prompt) and waits for
// it to exit. A declined prompt returns ErrCancelled.
func runElevated(ctx context.Context, file, params, dir string) (uint32, error) {
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return 0, err
	}
	filePtr, err := windows.UTF16PtrFromString(file)
	if err != nil {
		return 0, err
	}
	paramsPtr, err := windows.UTF16PtrFromString(params)
	if err != nil {
		return 0, err
	}
	dirPtr, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}

	sei := shellExecuteInfo{
		fMask:        seeMaskNoCloseProcess | seeMaskNoAsync,
		lpVerb:       verb,
		lpFile:       filePtr,
		lpParameters: paramsPtr,
		lpDirectory:  dirPtr,
		nShow:        swHide,
	}
	sei.cbSize = uint32(unsafe.Sizeof(sei))

	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&sei)))
	if r == 0 {
		if errno, ok := callErr.(syscall.Errno); ok && errno == errorCancelled {
			return 0, ErrCancelled
		}
		return 0, fmt.Errorf("could not start the installer: %w", callErr)
	}
	if sei.hProcess == 0 {
		return 0, errors.New("the installer started but Windows returned no process handle")
	}
	defer windows.CloseHandle(sei.hProcess)

	// WaitForSingleObject blocks, so wait in a goroutine to honour ctx.
	done := make(chan struct{})
	go func() {
		_, _ = windows.WaitForSingleObject(sei.hProcess, windows.INFINITE)
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		// Do not leave an elevated installer running unattended.
		_ = windows.TerminateProcess(sei.hProcess, 1)
		return 0, fmt.Errorf("driver installation timed out: %w", ctx.Err())
	}

	var code uint32
	if err := windows.GetExitCodeProcess(sei.hProcess, &code); err != nil {
		return 0, fmt.Errorf("could not read the installer exit code: %w", err)
	}
	return code, nil
}
