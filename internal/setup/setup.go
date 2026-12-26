// Package setup installs the build & flash toolchain PY32 Studio needs on a
// fresh PC, using only an internet connection:
//
//  1. PlatformIO Core — PlatformIO's portable Python 3.11 plus the official
//     get-platformio.py installer, which creates the penv in
//     %USERPROFILE%\.platformio (the same place the PlatformIO VSCode
//     extension uses).
//  2. The "ststm32" PlatformIO platform with its ARM GCC toolchain, which
//     the generated projects use to compile.
//  3. tinyocd (the ST-Link flasher) in a private virtual environment at
//     %LOCALAPPDATA%\Py32Studio\tinyocd-venv.
//
// Every step is skipped when its result is already present, so Ensure is
// safe to repeat and simply continues where an earlier, interrupted run
// stopped.
package setup

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"py32studio/internal/tools"
)

//go:embed files/get-platformio.py
var files embed.FS

// Options configures one Ensure run.
type Options struct {
	// Log receives human-readable progress lines (one line per call).
	Log func(string)
	// Progress receives short status texts for the status bar, e.g.
	// "downloading portable Python…". May be nil.
	Progress func(string)
}

// Report tells which pieces Ensure actually installed (false = already
// present).
type Report struct {
	PIOInstalled      bool
	PlatformInstalled bool
	TinyOCDInstalled  bool
}

// Needed reports whether anything was missing at all.
func (r Report) Needed() bool {
	return r.PIOInstalled || r.PlatformInstalled || r.TinyOCDInstalled
}

// Installed lists what was installed, for log/status messages.
func (r Report) Installed() []string {
	var out []string
	if r.PIOInstalled {
		out = append(out, "PlatformIO Core")
	}
	if r.PlatformInstalled {
		out = append(out, "ststm32 platform + ARM toolchain")
	}
	if r.TinyOCDInstalled {
		out = append(out, "tinyocd")
	}
	return out
}

// CoreDir is the PlatformIO core directory: PLATFORMIO_CORE_DIR when set,
// otherwise %USERPROFILE%\.platformio (the PlatformIO default).
func CoreDir() string {
	if d := strings.TrimSpace(os.Getenv("PLATFORMIO_CORE_DIR")); d != "" {
		return d
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".platformio")
}

// Ensure installs whatever is missing. ctx bounds the whole operation; a
// cancelled or timed-out ctx stops the running child process.
func Ensure(ctx context.Context, opts Options) (Report, error) {
	var rep Report
	log := opts.Log
	if log == nil {
		log = func(string) {}
	}
	progress := opts.Progress
	if progress == nil {
		progress = func(string) {}
	}

	core := CoreDir()
	venv := tools.TinyOCDVenvDir()
	log("PlatformIO core directory: " + core)
	log("tinyocd virtual environment: " + venv)

	// --- 1. PlatformIO Core ------------------------------------------------
	pio := filepath.Join(core, "penv", "Scripts", "platformio.exe")
	if !isFile(pio) {
		if found := tools.FindPIO(); found != "" {
			pio = found
			log("Using the existing PlatformIO Core at " + pio)
		}
	}
	if !isFile(pio) {
		log("")
		log("=== [1/3] PlatformIO Core — not installed yet, installing it now ===")
		if err := installPIO(ctx, core, log, progress); err != nil {
			return rep, fmt.Errorf("PlatformIO Core install failed: %w", err)
		}
		pio = filepath.Join(core, "penv", "Scripts", "platformio.exe")
		if !isFile(pio) {
			return rep, fmt.Errorf("the PlatformIO installer finished but %s is missing", pio)
		}
		rep.PIOInstalled = true
		log("PlatformIO Core installed: " + pio)
	} else {
		log("PlatformIO Core: already installed (" + pio + ")")
	}

	// --- 2. ststm32 platform + toolchain -------------------------------------
	platformCore := core
	if c := pioCoreDir(pio); c != "" {
		platformCore = c
	}
	platformDir := filepath.Join(platformCore, "platforms", "ststm32")
	if !dirExists(platformDir) {
		log("")
		log("=== [2/3] PlatformIO platform \"ststm32\" — not installed yet, installing it now ===")
		log("This downloads the platform and the ARM GCC toolchain (several hundred MB).")
		progress("installing ststm32 platform + ARM toolchain…")
		if err := runStream(ctx, core, childEnv(core), log, pio,
			"pkg", "install", "--global", "--platform", "platformio/ststm32"); err != nil {
			return rep, fmt.Errorf("installing the ststm32 platform failed: %w", err)
		}
		rep.PlatformInstalled = true
		if !dirExists(platformDir) {
			// PlatformIO may keep its global storage elsewhere when
			// PLATFORMIO_CORE_DIR is not honoured; the build will still try
			// to fetch the platform, so this is only worth a note.
			log("Note: " + platformDir + " was not found after the install command; PlatformIO may store the platform in another folder.")
		} else {
			log("Platform ststm32 installed.")
		}
	} else {
		log("PlatformIO platform ststm32: already installed")
	}

	// --- 3. tinyocd ------------------------------------------------------------
	if existing := tools.FindTinyOCD(); existing != "" {
		log("tinyocd: already installed (" + existing + ")")
	} else {
		log("")
		log("=== [3/3] tinyocd — not installed yet, installing it now ===")
		if err := installTinyOCD(ctx, core, venv, log, progress); err != nil {
			return rep, fmt.Errorf("tinyocd install failed: %w", err)
		}
		rep.TinyOCDInstalled = true
		log("tinyocd installed.")
	}

	return rep, nil
}

// installPIO unpacks PlatformIO's portable Python into <core>\python3 and
// runs the official installer script with it. The script creates
// <core>\penv and pip-installs PlatformIO Core there.
func installPIO(ctx context.Context, core string, log func(string), progress func(string)) error {
	py, err := ensurePython(ctx, core, log, progress)
	if err != nil {
		return err
	}

	script, err := files.ReadFile("files/get-platformio.py")
	if err != nil {
		return err
	}
	scriptPath := filepath.Join(core, ".cache", "get-platformio.py")
	if err := os.MkdirAll(filepath.Dir(scriptPath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(scriptPath, script, 0o644); err != nil {
		return err
	}

	progress("installing PlatformIO Core…")
	if err := runStream(ctx, filepath.Dir(scriptPath), childEnv(core), log, py,
		scriptPath, "--no-shutdown-piohome"); err != nil {
		return fmt.Errorf("PlatformIO installer: %w", err)
	}
	return nil
}

// ensurePython returns the portable Python in <core>\python3, downloading
// and unpacking it when it is not there yet.
func ensurePython(ctx context.Context, core string, log func(string), progress func(string)) (string, error) {
	pyDir := filepath.Join(core, "python3")
	py := filepath.Join(pyDir, "python.exe")
	if isFile(py) {
		return py, nil
	}

	client := newHTTPClient()
	src, err := portablePythonSource(ctx, client)
	if err != nil {
		return "", err
	}
	tmpDir := filepath.Join(core, ".cache", "tmp")
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		return "", err
	}
	archive := filepath.Join(tmpDir, src.Name)
	if isFile(archive) && src.SHA256 != "" {
		if got, err := fileSHA256(archive); err != nil || !strings.EqualFold(got, src.SHA256) {
			_ = os.Remove(archive)
		}
	}
	if !isFile(archive) {
		progress("downloading portable Python…")
		log(fmt.Sprintf("Downloading %s (%s)…", src.Name, humanBytes(src.Size)))
		if _, err := fetchToFile(ctx, client, src.URL, pioDownloadUA, archive, log); err != nil {
			return "", fmt.Errorf("download %s: %w", src.Name, err)
		}
	} else {
		log("Using the cached " + src.Name)
	}
	if src.SHA256 != "" {
		got, err := fileSHA256(archive)
		if err != nil {
			return "", err
		}
		if !strings.EqualFold(got, src.SHA256) {
			_ = os.Remove(archive)
			return "", fmt.Errorf("checksum mismatch for %s: got %s, want %s", src.Name, got, src.SHA256)
		}
	}

	progress("unpacking portable Python…")
	log("Unpacking portable Python into " + pyDir + " …")
	tmp := pyDir + ".unpack"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return "", err
	}
	n, err := extractTarGz(archive, tmp)
	if err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("unpack %s: %w", src.Name, err)
	}
	if !isFile(filepath.Join(tmp, "python.exe")) {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("%s did not contain python.exe", src.Name)
	}
	_ = os.RemoveAll(pyDir)
	if err := os.Rename(tmp, pyDir); err != nil {
		_ = os.RemoveAll(tmp)
		return "", fmt.Errorf("move portable Python into place: %w", err)
	}
	_ = os.Remove(archive)
	log(fmt.Sprintf("Portable Python unpacked (%d files).", n))
	return py, nil
}

// installTinyOCD creates the private tinyocd virtual environment with the
// portable Python and pip-installs tinyocd into it.
func installTinyOCD(ctx context.Context, core, venv string, log func(string), progress func(string)) error {
	py, err := ensurePython(ctx, core, log, progress)
	if err != nil {
		return err
	}
	env := childEnv(core)

	venvPy := filepath.Join(venv, "Scripts", "python.exe")
	if !isFile(venvPy) {
		progress("creating the tinyocd virtual environment…")
		if err := runStream(ctx, core, env, log, py, "-m", "venv", venv); err != nil {
			return fmt.Errorf("create virtual environment: %w", err)
		}
	}
	if !isFile(venvPy) {
		return fmt.Errorf("virtual environment was not created: %s is missing", venvPy)
	}

	// A fresh venv ships with an old pip; upgrade it, but do not fail the
	// whole setup if that single step cannot reach PyPI (the install below
	// reports real network errors).
	progress("upgrading pip in the tinyocd environment…")
	if err := runStream(ctx, core, env, log, venvPy,
		"-m", "pip", "install", "--upgrade", "pip"); err != nil {
		log("  (pip upgrade skipped: " + err.Error() + ")")
	}

	progress("installing tinyocd from PyPI…")
	log("Installing tinyocd (PyPI)…")
	if err := runStream(ctx, core, env, log, venvPy,
		"-m", "pip", "install", "--upgrade", "tinyocd"); err != nil {
		return fmt.Errorf("pip install tinyocd: %w", err)
	}
	if !isFile(filepath.Join(venv, "Scripts", "tinyocd.exe")) {
		return errors.New("pip finished but tinyocd.exe is missing from the new virtual environment")
	}
	return nil
}

// pioCoreDir derives the PlatformIO core directory from a pio executable
// laid out as <core>\penv\Scripts\platformio.exe. It returns "" when the
// executable does not follow that layout.
func pioCoreDir(pioExe string) string {
	scripts := filepath.Dir(pioExe)
	penv := filepath.Dir(scripts)
	if strings.EqualFold(filepath.Base(penv), "penv") {
		return filepath.Dir(penv)
	}
	return ""
}

// childEnv returns the current environment with the Python/PIP settings the
// installers need and the PlatformIO core directory pinned to coreDir.
// Inherited Python virtual-environment variables are dropped so they cannot
// redirect the portable interpreter.
func childEnv(coreDir string) []string {
	overrides := map[string]string{
		"PLATFORMIO_CORE_DIR":                 coreDir,
		"PYTHONUTF8":                          "1",
		"PYTHONIOENCODING":                    "utf-8",
		"PYTHONUNBUFFERED":                    "1",
		"PIP_DISABLE_PIP_VERSION_CHECK":       "1",
		"PIP_NO_INPUT":                        "1",
		"PLATFORMIO_NO_ANSI":                  "1",
		"PLATFORMIO_SETTING_ENABLE_TELEMETRY": "No",
	}
	drop := map[string]bool{
		"PYTHONHOME": true, "PYTHONPATH": true, "PYTHONSTARTUP": true,
		"VIRTUAL_ENV": true, "CONDA_PREFIX": true, "PYTHONEXEPATH": true,
	}
	base := os.Environ()
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		up := strings.ToUpper(k)
		if _, skip := overrides[up]; skip || drop[up] {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func isFile(p string) bool {
	if p == "" {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
