// Package driver installs ST's WinUSB driver for ST-Link probes
// (STSW-LINK009: stlink_dbg_winusb.inf + WinUSB co-installers + dpinst).
//
// tinyocd talks to ST-Link V2 / V2-1 through libusb, which needs the probe
// bound to the WinUSB driver. Windows often installs it automatically, but
// a fresh ST-Link V2 (VID_0483&PID_3748) may show up with no driver at all.
package driver

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// The STSW-LINK009 WinUSB driver package, copied unmodified from the ST
// package (dpinst_amd64.exe 2.1, stlink_dbg_winusb.inf 1.01, signed .cat
// catalogs and the WinUSB/WDF co-installers for amd64).
//
//go:embed files
var files embed.FS

// ErrCancelled reports that the administrator (UAC) prompt was declined.
var ErrCancelled = errors.New("the administrator prompt was declined")

// ErrUnsupported reports that driver installation is only available on Windows.
var ErrUnsupported = errors.New("driver installation is only supported on Windows")

// Result is the decoded exit code of dpinst (DWORD 0xWWXXYYZZ).
type Result struct {
	ExitCode  uint32
	Installed bool // the driver was bound to a device (0xZZ packages)
	Stored    bool // copied to the driver store, will apply once a probe is plugged in (0xYY)
	Failed    bool // 0x80 in 0xWW, or any package failed (0xXX)
	Reboot    bool // 0x40 in 0xWW: a restart is needed to finish
}

// Decode turns a dpinst exit code into a Result.
func Decode(code uint32) Result {
	ww, xx, yy, zz := byte(code>>24), byte(code>>16), byte(code>>8), byte(code)
	return Result{
		ExitCode:  code,
		Installed: zz > 0,
		Stored:    yy > 0,
		Failed:    ww&0x80 != 0 || xx > 0,
		Reboot:    ww&0x40 != 0,
	}
}

// Dir is where the driver package is unpacked:
// %LOCALAPPDATA%\Py32Studio\stlink-driver
func Dir() string {
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		return filepath.Join(local, "Py32Studio", "stlink-driver")
	}
	cache, err := os.UserCacheDir()
	if err != nil || cache == "" {
		cache = os.TempDir()
	}
	return filepath.Join(cache, "Py32Studio", "stlink-driver")
}

// Installer returns the path of the elevated installer and its arguments.
func Installer() (exe string, args []string) {
	// /SW hides dpinst's own wizard pages and /SE the EULA page. Quiet
	// mode (/S) is deliberately NOT used: ST's 2015 catalog is signed but
	// its publisher certificate is not in Windows' Trusted Publishers
	// store yet, so Windows has to show its "Would you like to install
	// this device software?" prompt. /S suppresses that prompt and the
	// install then fails with 0xE0000242.
	return filepath.Join(Dir(), "dpinst_amd64.exe"), []string{"/SW", "/SE"}
}

// Extract writes the embedded driver package to Dir() and returns the
// dpinst.exe path inside it.
func Extract() (string, error) {
	dir := Dir()
	err := fs.WalkDir(files, "files", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, "files")
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" {
			return nil
		}
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		return "", fmt.Errorf("unpack driver package: %w", err)
	}
	exe, _ := Installer()
	if st, err := os.Stat(exe); err != nil || st.IsDir() {
		return "", fmt.Errorf("driver package is incomplete: %s is missing", exe)
	}
	return exe, nil
}

// Install extracts the driver package and runs dpinst.exe elevated. The
// user confirms a UAC prompt; Install blocks until dpinst exits or ctx is
// done. onStarting is called right before the UAC prompt is requested.
func Install(ctx context.Context, onStarting func()) (Result, error) {
	exe, err := Extract()
	if err != nil {
		return Result{}, err
	}
	_, args := Installer()
	if onStarting != nil {
		onStarting()
	}
	code, err := runElevated(ctx, exe, strings.Join(args, " "), filepath.Dir(exe))
	if err != nil {
		return Result{}, err
	}
	return Decode(code), nil
}
