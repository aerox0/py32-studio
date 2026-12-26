// Package tools locates the external programs PY32 Studio drives:
// PlatformIO Core, tinyocd and VS Code.
package tools

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Paths holds the resolved locations of the external tools. An empty
// string means the tool was not found.
type Paths struct {
	PIO     string // PlatformIO Core CLI (platformio.exe / pio)
	TinyOCD string // tinyocd (ST-Link flasher)
	VSCode  string // VS Code (Code.exe, or code.cmd as a fallback)
}

// Discover locates all external tools on this machine.
func Discover() Paths {
	return Paths{
		PIO:     FindPIO(),
		TinyOCD: FindTinyOCD(),
		VSCode:  FindVSCode(),
	}
}

func isFile(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func envPath(name string) string {
	p := strings.TrimSpace(os.Getenv(name))
	if isFile(p) {
		return p
	}
	return ""
}

// FindPIO returns the PlatformIO Core executable. The standard
// installation in %USERPROFILE%\.platformio\penv is preferred, then
// PLATFORMIO_CORE_DIR, then PATH. PY32_PIO overrides all of them.
func FindPIO() string {
	if p := envPath("PY32_PIO"); p != "" {
		return p
	}
	rels := []string{
		filepath.Join("penv", "Scripts", "platformio.exe"),
		filepath.Join("penv", "Scripts", "pio.exe"),
		filepath.Join("penv", "bin", "platformio"),
		filepath.Join("penv", "bin", "pio"),
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		for _, rel := range rels {
			if p := filepath.Join(home, ".platformio", rel); isFile(p) {
				return p
			}
		}
	}
	if core := strings.TrimSpace(os.Getenv("PLATFORMIO_CORE_DIR")); core != "" {
		for _, rel := range rels {
			if p := filepath.Join(core, rel); isFile(p) {
				return p
			}
		}
	}
	for _, name := range []string{"platformio", "pio"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// TinyOCDVenvDir is the private virtual environment the "Setup tools" step
// creates for tinyocd: %LOCALAPPDATA%\Py32Studio\tinyocd-venv.
func TinyOCDVenvDir() string {
	base := strings.TrimSpace(os.Getenv("LOCALAPPDATA"))
	if base == "" {
		if cache, err := os.UserCacheDir(); err == nil && cache != "" {
			base = cache
		} else {
			base = os.TempDir()
		}
	}
	return filepath.Join(base, "Py32Studio", "tinyocd-venv")
}

// FindTinyOCD returns the tinyocd executable installed by the PY32 Studio
// setup (in TinyOCDVenvDir). PY32_TINYOCD overrides it, then PATH is tried.
func FindTinyOCD() string {
	if p := envPath("PY32_TINYOCD"); p != "" {
		return p
	}
	venv := TinyOCDVenvDir()
	for _, rel := range []string{
		filepath.Join("Scripts", "tinyocd.exe"),
		filepath.Join("bin", "tinyocd"),
	} {
		if p := filepath.Join(venv, rel); isFile(p) {
			return p
		}
	}
	if p, err := exec.LookPath("tinyocd"); err == nil {
		return p
	}
	return ""
}

// FindVSCode returns the VS Code executable. PY32_VSCODE overrides the
// lookup; otherwise the standard install locations are checked, then
// code.cmd on PATH (resolving Code.exe next to its bin folder).
func FindVSCode() string {
	if p := envPath("PY32_VSCODE"); p != "" {
		return p
	}
	var candidates []string
	if local := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); local != "" {
		candidates = append(candidates,
			filepath.Join(local, "Programs", "Microsoft VS Code", "Code.exe"),
			filepath.Join(local, "Programs", "Microsoft VS Code Insiders", "Code - Insiders.exe"),
		)
	}
	if pf := strings.TrimSpace(os.Getenv("ProgramFiles")); pf != "" {
		candidates = append(candidates, filepath.Join(pf, "Microsoft VS Code", "Code.exe"))
	}
	if pf86 := strings.TrimSpace(os.Getenv("ProgramFiles(x86)")); pf86 != "" {
		candidates = append(candidates, filepath.Join(pf86, "Microsoft VS Code", "Code.exe"))
	}
	for _, c := range candidates {
		if isFile(c) {
			return c
		}
	}
	if p, err := exec.LookPath("code.cmd"); err == nil {
		full, absErr := filepath.Abs(p)
		if absErr != nil {
			full = p
		}
		// <install>\bin\code.cmd -> <install>\Code.exe
		exe := filepath.Join(filepath.Dir(filepath.Dir(full)), "Code.exe")
		if isFile(exe) {
			return exe
		}
		return full
	}
	if p, err := exec.LookPath("code"); err == nil {
		return p
	}
	return ""
}

// OpenInVSCode opens dir in a new VS Code window without blocking.
func OpenInVSCode(code, dir string) error {
	if code == "" {
		return errors.New("VS Code was not found (looked for Code.exe and code.cmd)")
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return fmt.Errorf("project folder does not exist: %s", dir)
	}
	var cmd *exec.Cmd
	low := strings.ToLower(code)
	switch {
	case strings.HasSuffix(low, ".cmd") || strings.HasSuffix(low, ".bat"):
		// The CLI script (code.cmd) starts / talks to VS Code and exits.
		// Running it hidden keeps its brief cmd.exe window off the screen;
		// the VS Code window itself is created by the editor, not by cmd.
		cmd = exec.Command("cmd.exe", "/c", code, dir)
		HideWindow(cmd)
	case strings.HasSuffix(low, ".exe"):
		// Code.exe is a GUI executable, so it never opens a console window
		// and must NOT be started with HideWindow: that sets SW_HIDE in its
		// STARTUPINFO, and VS Code then creates its first window hidden —
		// the editor runs, but no window is ever visible.
		cmd = exec.Command(code, dir)
	default:
		cmd = exec.Command(code, dir)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
