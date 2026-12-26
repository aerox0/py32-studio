package setup_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"py32studio/internal/project"
	"py32studio/internal/runner"
	"py32studio/internal/setup"
	"py32studio/internal/tools"
)

// TestEnsureFreshPC exercises the whole "Setup tools" path the way a fresh
// PC would: an empty profile (%USERPROFILE% and %LOCALAPPDATA% pointing into
// a scratch folder) with no PlatformIO and no tinyocd anywhere. It is opt-in
// because it downloads ~500 MB and flashes the attached board:
//
//	$env:PY32_SETUP_TEST_ROOT = "$env:TEMP\py32setup-test"
//	go test ./internal/setup -run TestEnsureFreshPC -v -timeout 60m
func TestEnsureFreshPC(t *testing.T) {
	root := strings.TrimSpace(os.Getenv("PY32_SETUP_TEST_ROOT"))
	if root == "" {
		t.Skip("set PY32_SETUP_TEST_ROOT to a scratch folder to run the fresh-PC integration test")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "home")
	local := filepath.Join(root, "local")
	temp := filepath.Join(root, "temp")
	for _, d := range []string{filepath.Join(home, "Documents"), local, temp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Point everything user-specific at the scratch profile.
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("TEMP", temp)
	t.Setenv("TMP", temp)
	t.Setenv("HOMEDRIVE", filepath.VolumeName(home))
	t.Setenv("HOMEPATH", strings.TrimPrefix(home, filepath.VolumeName(home)))
	for _, k := range []string{"PLATFORMIO_CORE_DIR", "PY32_PIO", "PY32_TINYOCD", "PY32_VSCODE", "PYTHONHOME", "PYTHONPATH", "VIRTUAL_ENV"} {
		t.Setenv(k, "")
	}

	if p := tools.Discover(); p.PIO != "" || p.TinyOCD != "" {
		t.Fatalf("test profile is not clean: PIO=%q TinyOCD=%q", p.PIO, p.TinyOCD)
	}

	start := time.Now()
	logf := func(s string) {
		t.Logf("[%6.1fs] %s", time.Since(start).Seconds(), s)
	}
	lastProgress := ""
	rep, err := setup.Ensure(context.Background(), setup.Options{
		Log: logf,
		Progress: func(s string) {
			if s != lastProgress {
				lastProgress = s
				logf("progress: " + s)
			}
		},
	})
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if !rep.PIOInstalled || !rep.PlatformInstalled || !rep.TinyOCDInstalled {
		t.Fatalf("fresh profile: expected everything to be installed, got %+v", rep)
	}
	logf("installed: " + strings.Join(rep.Installed(), ", "))

	paths := tools.Discover()
	wantPIO := filepath.Join(home, ".platformio", "penv", "Scripts", "platformio.exe")
	wantTiny := filepath.Join(local, "Py32Studio", "tinyocd-venv", "Scripts", "tinyocd.exe")
	if !strings.EqualFold(paths.PIO, wantPIO) {
		t.Errorf("PIO = %q, want %q", paths.PIO, wantPIO)
	}
	if !strings.EqualFold(paths.TinyOCD, wantTiny) {
		t.Errorf("TinyOCD = %q, want %q", paths.TinyOCD, wantTiny)
	}
	if _, err := os.Stat(filepath.Join(home, ".platformio", "platforms", "ststm32")); err != nil {
		t.Errorf("ststm32 platform: %v", err)
	}

	// A second run must be a no-op.
	rep2, err := setup.Ensure(context.Background(), setup.Options{Log: logf})
	if err != nil {
		t.Fatalf("second Ensure: %v", err)
	}
	if rep2.Needed() {
		t.Errorf("second Ensure installed something again: %+v", rep2)
	}

	// Generate a project in the scratch profile, build it with the freshly
	// installed PlatformIO and flash it with the freshly installed tinyocd.
	gen, err := project.Generate(project.Options{
		Name:     "Blink",
		Dest:     filepath.Join(home, "Documents", "PY32Projects"),
		Template: "blink",
	})
	if err != nil {
		t.Fatalf("generate project: %v", err)
	}
	extra := []string{"PY32_TINYOCD=" + paths.TinyOCD}

	build := runner.Build(context.Background(), paths.PIO, gen.Dir, extra, logf)
	if !build.Success {
		t.Fatalf("build failed (exit %d, %v):\n%s", build.ExitCode, build.Err, strings.Join(build.Lines, "\n"))
	}
	logf("build: " + build.Usage.Summary())

	up := runner.Upload(context.Background(), paths.PIO, gen.Dir, extra, logf)
	if !up.Success || !up.Verified {
		t.Fatalf("compile & flash failed (exit %d, verified=%v):\n%s", up.ExitCode, up.Verified, strings.Join(up.Lines, "\n"))
	}
	logf(fmt.Sprintf("flash: %d bytes written and verified in %.1f s", up.FlashBytes, up.Duration.Seconds()))

	if out := up.Output; !strings.Contains(out, "SUCCESS: Found ST-Link") {
		t.Errorf("flash output does not show tinyocd talking to the probe:\n%s", out)
	}
}
