package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"py32studio/internal/driver"
	"py32studio/internal/probe"
	"py32studio/internal/project"
	"py32studio/internal/runner"
	"py32studio/internal/setup"
	"py32studio/internal/tools"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// TargetStatus is what is known about the attached target chip.
//
// State is "" while unknown/checking, "ok" when tinyocd connected to the
// chip, "driver" when the ST-Link is on USB but tinyocd cannot open it,
// "no-target" when the probe works but the chip does not answer, and
// "no-tool" when tinyocd itself is missing.
type TargetStatus struct {
	State      string
	Probe      string
	Chip       string
	FlashBytes int
	Voltage    string
	Locked     bool
	Error      string
}

// App is the whole PY32 Studio state: signals the view binds to plus a few
// plain fields used by the background goroutines.
type App struct {
	// paths holds the resolved PlatformIO / tinyocd / VS Code locations. It
	// is swapped atomically after "Setup tools" installs something.
	paths atomic.Pointer[tools.Paths]

	// Project form and selection.
	nameSig  *ui.Signal[string]
	destSig  *ui.Signal[string]
	blinkSig *ui.Signal[bool]
	dirSig   *ui.Signal[string]

	// Task status line.
	busySig       *ui.Signal[bool]
	statusSig     *ui.Signal[string]
	statusKindSig *ui.Signal[string] // idle | busy | ok | error

	// Device (ST-Link + target) state.
	probeFoundSig  *ui.Signal[bool]
	probeTitleSig  *ui.Signal[string]
	probeSerialSig *ui.Signal[string]
	probeDriverSig *ui.Signal[string] // Windows driver service, "" when none is bound
	infoBusySig    *ui.Signal[bool]
	installingSig  *ui.Signal[bool] // driver installation in progress
	setupSig       *ui.Signal[bool] // tool setup in progress
	targetSig      *ui.Signal[TargetStatus]

	// Last build's memory usage.
	usageSig *ui.Signal[runner.Usage]

	// Console text.
	logSig *ui.Signal[string]

	busy atomic.Bool

	// detectCh wakes deviceLoop for an immediate manual check.
	detectCh chan bool

	logMu    sync.Mutex
	logBuf   strings.Builder
	logDirty bool
}

const maxLogBytes = 96 * 1024

func newApp() *App {
	paths := tools.Discover()
	s := loadSettings()

	dest := s.LastDest
	if dest == "" {
		dest = project.DefaultDest()
	}
	dir := ""
	if s.LastProject != "" && isProjectDir(s.LastProject) {
		dir = s.LastProject
	}
	if dir == "" {
		// A Blink project generated earlier is a convenient starting point.
		if def := filepath.Join(project.DefaultDest(), "Blink"); isProjectDir(def) {
			dir = def
		}
	}

	a := &App{
		nameSig:        ui.NewSignal("Blink"),
		destSig:        ui.NewSignal(dest),
		blinkSig:       ui.NewSignal(true),
		dirSig:         ui.NewSignal(dir),
		busySig:        ui.NewSignal(false),
		statusSig:      ui.NewSignal("Ready"),
		statusKindSig:  ui.NewSignal("idle"),
		probeFoundSig:  ui.NewSignal(false),
		probeTitleSig:  ui.NewSignal(""),
		probeSerialSig: ui.NewSignal(""),
		probeDriverSig: ui.NewSignal(""),
		infoBusySig:    ui.NewSignal(false),
		installingSig:  ui.NewSignal(false),
		setupSig:       ui.NewSignal(false),
		targetSig:      ui.NewSignal(TargetStatus{}),
		usageSig:       ui.NewSignal(runner.Usage{}),
		logSig:         ui.NewSignal(""),
		detectCh:       make(chan bool, 1),
	}
	a.setToolPaths(paths)

	a.logLine(fmt.Sprintf("PY32 Studio %s — Puya PY32F002B build & flash", project.Version))
	if dir != "" {
		a.logLine("Project:    " + dir)
	} else {
		a.logLine("Project:    none selected yet")
	}
	a.logToolPaths(paths)
	if paths.PIO == "" || paths.TinyOCD == "" {
		a.logLine("Missing tools can be downloaded and installed with the \"Setup tools\" button (internet required).")
	}
	if dir == "" {
		a.logLine("Create a project below (default name Blink) or open an existing folder.")
	}
	return a
}

// toolPaths returns the current tool locations (never nil).
func (a *App) toolPaths() tools.Paths {
	if p := a.paths.Load(); p != nil {
		return *p
	}
	return tools.Paths{}
}

func (a *App) setToolPaths(p tools.Paths) {
	a.paths.Store(&p)
}

func (a *App) logToolPaths(p tools.Paths) {
	a.logLine("PlatformIO: " + orMissing(p.PIO, "not found — click \"Setup tools\" to install it"))
	a.logLine("tinyocd:    " + orMissing(p.TinyOCD, "not found — click \"Setup tools\" to install it"))
	a.logLine("VS Code:    " + orMissing(p.VSCode, "not found (optional)"))
}

func orMissing(p, missing string) string {
	if p == "" {
		return missing
	}
	return p
}

func isProjectDir(dir string) bool {
	if dir == "" {
		return false
	}
	st, err := os.Stat(filepath.Join(dir, "platformio.ini"))
	return err == nil && !st.IsDir()
}

// ---- logging -------------------------------------------------------------

// logLine appends one line to the console buffer. The buffer is flushed to
// the logSig signal by logLoop a few times per second, which keeps a fast
// build from re-rendering the console on every single line.
func (a *App) logLine(s string) {
	a.logMu.Lock()
	a.logBuf.WriteString(s)
	a.logBuf.WriteByte('\n')
	if a.logBuf.Len() > 8*maxLogBytes {
		txt := a.logBuf.String()
		cut := len(txt) - 2*maxLogBytes
		if i := strings.IndexByte(txt[cut:], '\n'); i >= 0 {
			cut += i + 1
		} else {
			cut = len(txt)
		}
		rest := txt[cut:]
		a.logBuf.Reset()
		a.logBuf.WriteString(rest)
	}
	a.logDirty = true
	a.logMu.Unlock()
}

func (a *App) logLoop() {
	t := time.NewTicker(100 * time.Millisecond)
	defer t.Stop()
	for range t.C {
		a.flushLog()
	}
}

func (a *App) flushLog() {
	a.logMu.Lock()
	if !a.logDirty {
		a.logMu.Unlock()
		return
	}
	txt := a.logBuf.String()
	a.logDirty = false
	a.logMu.Unlock()

	if len(txt) > maxLogBytes {
		cut := len(txt) - maxLogBytes
		if i := strings.IndexByte(txt[cut:], '\n'); i >= 0 {
			cut += i + 1
		}
		txt = "... earlier output trimmed ...\n" + txt[cut:]
	}
	a.logSig.Set(txt)
}

func (a *App) clearLog() {
	a.logMu.Lock()
	a.logBuf.Reset()
	a.logDirty = true
	a.logMu.Unlock()
}

// ---- status helpers ------------------------------------------------------

func (a *App) setStatus(kind, text string) {
	a.statusKindSig.Set(kind)
	a.statusSig.Set(text)
}

// warn logs an error and shows it in the status line.
func (a *App) warn(text string) {
	a.logLine("ERROR: " + text)
	a.setStatus("error", text)
}

func (a *App) startBusy(label string) bool {
	if !a.busy.CompareAndSwap(false, true) {
		return false
	}
	a.busySig.Set(true)
	a.setStatus("busy", label)
	return true
}

func (a *App) endBusy() {
	a.busy.Store(false)
	a.busySig.Set(false)
}

// setProject makes dir the current project and remembers it.
func (a *App) setProject(dir, dest string) {
	a.dirSig.Set(dir)
	a.usageSig.Set(runner.Usage{})
	s := loadSettings()
	s.LastProject = dir
	if dest != "" {
		s.LastDest = dest
	}
	saveSettings(s)
}

// ---- project actions -----------------------------------------------------

// createProject creates a new project from the form values.
func (a *App) createProject() {
	name := strings.TrimSpace(a.nameSig.Peek())
	dest := strings.TrimSpace(a.destSig.Peek())
	if dest == "" {
		dest = project.DefaultDest()
	}
	if name == "" {
		a.warn("Enter a project name first.")
		return
	}
	tmpl := "blank"
	if a.blinkSig.Peek() {
		tmpl = "blink"
	}
	if !a.startBusy("Creating project...") {
		return
	}
	go func() {
		defer a.endBusy()
		res, err := project.Generate(project.Options{Name: name, Dest: dest, Template: tmpl})
		if err != nil {
			a.warn("Could not create project: " + err.Error())
			return
		}
		a.setProject(res.Dir, dest)
		a.logLine("")
		a.logLine(fmt.Sprintf("Created %s project %q (%d files, %.2f MB)", tmpl, name, res.Files, float64(res.Bytes)/(1024*1024)))
		a.logLine("  " + res.Dir)
		a.logLine("  Next: click \"Open in VSCode\", edit src\\main.c, then press Compile & Flash.")
		a.setStatus("ok", "Project created — open it in VSCode to edit src\\main.c, then press Compile & Flash.")
	}()
}

// openExistingDialog lets the user pick an existing project folder.
func (a *App) openExistingDialog() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Title:     "Select a PY32 Studio project folder",
			Directory: true,
		})
		if err != nil {
			a.warn("Folder dialog failed: " + err.Error())
			return
		}
		if len(paths) == 0 {
			return
		}
		dir := paths[0]
		if !isProjectDir(dir) {
			a.warn("That folder has no platformio.ini — pick the project folder itself (the one that contains platformio.ini).")
			return
		}
		a.setProject(dir, "")
		a.logLine("")
		a.logLine("Opened project: " + dir)
		a.setStatus("ok", "Project opened: "+dir)
	}()
}

// browseDestDialog lets the user pick the folder in which projects are created.
func (a *App) browseDestDialog() {
	start := strings.TrimSpace(a.destSig.Peek())
	go func() {
		opts := mygo.OpenDialogOptions{
			Title:     "Choose where to create projects",
			Directory: true,
		}
		if start != "" {
			opts.DefaultPath = start
		}
		paths, err := mygo.Dialog.Open(opts)
		if err != nil {
			a.warn("Folder dialog failed: " + err.Error())
			return
		}
		if len(paths) == 0 {
			return
		}
		a.destSig.Set(paths[0])
	}()
}

// openVSCode opens the current project in VS Code.
func (a *App) openVSCode() {
	dir := a.dirSig.Peek()
	if dir == "" {
		a.warn("No project selected — create or open a project first.")
		return
	}
	vscode := a.toolPaths().VSCode
	if vscode == "" {
		a.warn("VS Code was not found (looked for Code.exe and code.cmd). Install VS Code and restart PY32 Studio.")
		return
	}
	if err := tools.OpenInVSCode(vscode, dir); err != nil {
		a.warn("Could not open VS Code: " + err.Error())
		return
	}
	a.logLine("Opened in VS Code: " + dir)
	a.setStatus("ok", "Opened project in VS Code — edit src\\main.c, save, then press Compile & Flash.")
}

// ---- build / flash actions ----------------------------------------------

func (a *App) compile()      { a.runBuild(false) }
func (a *App) compileFlash() { a.runBuild(true) }

func (a *App) runBuild(flash bool) {
	dir := a.dirSig.Peek()
	if dir == "" {
		a.warn("No project selected — create a new project or open an existing folder first.")
		return
	}
	if !isProjectDir(dir) {
		a.warn("Not a PY32 Studio / PlatformIO project (platformio.ini missing): " + dir)
		return
	}
	paths := a.toolPaths()
	if paths.PIO == "" {
		a.warn("PlatformIO was not found — click Setup tools to download and install it (internet required).")
		return
	}
	if flash && paths.TinyOCD == "" {
		a.warn("tinyocd was not found — click Setup tools to install it (internet required), or set PY32_TINYOCD to tinyocd.exe.")
		return
	}

	label := "Compiling..."
	if flash {
		label = "Compiling & flashing..."
	}
	if !a.startBusy(label) {
		return
	}

	extra := []string{}
	if paths.TinyOCD != "" {
		// tools\flash.cmd prefers PY32_TINYOCD over its saved path.
		extra = append(extra, "PY32_TINYOCD="+paths.TinyOCD)
	}
	go func() {
		defer a.endBusy()
		a.logLine("")
		if flash {
			a.logLine("=== Compile & Flash: " + dir + " ===")
		} else {
			a.logLine("=== Compile: " + dir + " ===")
		}
		var res runner.Result
		if flash {
			res = runner.Upload(context.Background(), paths.PIO, dir, extra, a.logLine)
		} else {
			res = runner.Build(context.Background(), paths.PIO, dir, extra, a.logLine)
		}
		a.finishBuild(&res, flash)
	}()
}

func (a *App) finishBuild(res *runner.Result, flash bool) {
	if res.Usage.Known {
		a.usageSig.Set(res.Usage)
	}
	secs := res.Duration.Seconds()
	switch {
	case res.Success && flash && res.Verified:
		msg := fmt.Sprintf("Flash OK — %d bytes written and verified (%.1f s)", res.FlashBytes, secs)
		a.logLine("=== " + msg + " ===")
		a.setStatus("ok", msg)
	case res.Success && flash:
		msg := fmt.Sprintf("Upload finished (%.1f s)", secs)
		if res.Usage.Known {
			msg = fmt.Sprintf("Upload finished — %s (%.1f s)", res.Usage.Summary(), secs)
		}
		a.logLine("=== " + msg + " ===")
		a.setStatus("ok", msg)
	case res.Success:
		msg := fmt.Sprintf("Compile succeeded in %.1f s", secs)
		if res.Usage.Known {
			msg = fmt.Sprintf("Compile succeeded — %s (%.1f s)", res.Usage.Summary(), secs)
		}
		a.logLine("=== " + msg + " ===")
		a.setStatus("ok", msg)
	case flash && res.SawUpload:
		msg := flashFailure(res.Output)
		a.logLine("=== " + msg + " ===")
		a.setStatus("error", msg)
	default:
		msg := "Compile failed — " + firstError(res.Lines, res.Err)
		a.logLine("=== " + msg + " ===")
		a.setStatus("error", msg)
	}
}

// flashOnly flashes the existing firmware.bin without rebuilding.
func (a *App) flashOnly() {
	dir := a.dirSig.Peek()
	if dir == "" {
		a.warn("No project selected — create a new project or open an existing folder first.")
		return
	}
	if !isProjectDir(dir) {
		a.warn("Not a PY32 Studio / PlatformIO project (platformio.ini missing): " + dir)
		return
	}
	tinyocd := a.toolPaths().TinyOCD
	if tinyocd == "" {
		a.warn("tinyocd was not found — click Setup tools to install it (internet required), or set PY32_TINYOCD to tinyocd.exe.")
		return
	}
	bin := runner.FirmwareBin(dir)
	if st, err := os.Stat(bin); err != nil || st.IsDir() {
		a.warn("No firmware.bin yet — press Compile first (looked for " + bin + ").")
		return
	}
	if !a.startBusy("Flashing firmware.bin...") {
		return
	}
	go func() {
		defer a.endBusy()
		a.logLine("")
		a.logLine("=== Flash only: " + bin + " ===")
		res := runner.FlashBin(context.Background(), tinyocd, bin, a.logLine)
		secs := res.Duration.Seconds()
		if res.Success && res.Verified {
			msg := fmt.Sprintf("Flash OK — %d bytes written and verified (%.1f s)", res.FlashBytes, secs)
			a.logLine("=== " + msg + " ===")
			a.setStatus("ok", msg)
			return
		}
		if res.Success {
			a.setStatus("ok", fmt.Sprintf("Flash finished in %.1f s — check the console for details", secs))
			return
		}
		msg := flashFailure(res.Output)
		a.logLine("=== " + msg + " ===")
		a.setStatus("error", msg)
	}()
}

// clean removes the build output.
func (a *App) clean() {
	dir := a.dirSig.Peek()
	if dir == "" {
		a.warn("No project selected — create a new project or open an existing folder first.")
		return
	}
	if !isProjectDir(dir) {
		a.warn("Not a PY32 Studio / PlatformIO project (platformio.ini missing): " + dir)
		return
	}
	pio := a.toolPaths().PIO
	if pio == "" {
		a.warn("PlatformIO was not found — click Setup tools to download and install it (internet required).")
		return
	}
	if !a.startBusy("Cleaning build output...") {
		return
	}
	go func() {
		defer a.endBusy()
		a.logLine("")
		a.logLine("=== Clean: " + dir + " ===")
		res := runner.Clean(context.Background(), pio, dir, nil, a.logLine)
		if res.Success {
			a.usageSig.Set(runner.Usage{})
			msg := fmt.Sprintf("Build output cleaned (%.1f s)", res.Duration.Seconds())
			a.logLine("=== " + msg + " ===")
			a.setStatus("ok", msg)
			return
		}
		msg := "Clean failed — " + firstError(res.Lines, res.Err)
		a.logLine("=== " + msg + " ===")
		a.setStatus("error", msg)
	}()
}

// detectClick asks deviceLoop for an immediate manual probe/target check.
func (a *App) detectClick() {
	a.logLine("")
	a.logLine("Checking for ST-Link / target...")
	select {
	case a.detectCh <- true:
	default:
	}
}

// installDrivers unpacks ST's ST-Link WinUSB driver (STSW-LINK009, embedded
// in the exe) and runs its installer elevated. Windows shows a UAC prompt;
// after the install the probe is re-checked automatically. It also works
// without a probe plugged in: the driver is then stored and applied as soon
// as a matching ST-Link shows up.
func (a *App) installDrivers() {
	if !a.startBusy("Installing ST-Link driver — confirm the Windows prompts…") {
		return
	}
	a.installingSig.Set(true)
	go func() {
		a.logLine("")
		a.logLine("=== Install ST-Link USB driver (STSW-LINK009: stlink_dbg_winusb.inf / WinUSB) ===")
		a.logLine("Package: " + driver.Dir())

		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		defer cancel()
		res, err := driver.Install(ctx, func() {
			a.logLine("Waiting for Windows approval: click Yes on the administrator (UAC) prompt,")
			a.logLine("then Install on the \"Windows Security\" prompt for STMicroelectronics software…")
		})
		a.installingSig.Set(false)

		switch {
		case errors.Is(err, driver.ErrCancelled):
			a.endBusy()
			a.logLine("Driver installation cancelled — the administrator prompt was declined or timed out.")
			a.setStatus("error", "Driver installation cancelled — administrator rights are required.")
			return
		case err != nil:
			a.endBusy()
			a.warn("Driver installation failed: " + err.Error())
			return
		case res.Failed:
			a.endBusy()
			a.logLine(fmt.Sprintf("dpinst exit code 0x%08X → the driver package was not installed.", res.ExitCode))
			if res.ExitCode == 0x80010000 {
				a.warn("Driver installation did not complete — if a \"Windows Security\" prompt asked whether to install STMicroelectronics software, click Install drivers again and answer Install (not Don't Install).")
			} else {
				a.warn(fmt.Sprintf("Driver installation failed (dpinst exit code 0x%08X) — right-click the ST-Link in Device Manager → Update driver → browse to %s.", res.ExitCode, driver.Dir()))
			}
			return
		}

		a.logLine(fmt.Sprintf("dpinst exit code 0x%08X", res.ExitCode))
		var msg string
		switch {
		case res.Installed && res.Reboot:
			msg = "ST-Link driver installed — restart Windows to finish, then press Detect."
		case res.Installed:
			msg = "ST-Link driver installed."
		case res.Stored:
			msg = "ST-Link driver installed in the Windows driver store — it will be applied automatically when a probe is plugged in."
		default:
			msg = fmt.Sprintf("ST-Link driver installer finished (code 0x%08X).", res.ExitCode)
		}
		a.logLine("=== " + msg + " ===")
		a.endBusy()
		a.setStatus("ok", msg)

		// Wake deviceLoop for an immediate verbose re-check of the probe.
		// The driver binding usually appears in the registry within a second
		// or two; deviceLoop also re-checks on every key change.
		select {
		case a.detectCh <- true:
		default:
		}
	}()
}

// setupTools makes a fresh PC ready for PY32 Studio: it downloads and
// installs PlatformIO Core, the ststm32 platform with its ARM GCC toolchain
// and tinyocd (each step is skipped when it is already present). Needs
// internet access; nothing has to be installed beforehand.
func (a *App) setupTools() {
	if !a.startBusy("Setting up tools (PlatformIO + ARM toolchain + tinyocd) — downloading, this can take several minutes…") {
		return
	}
	a.setupSig.Set(true)
	go func() {
		a.logLine("")
		a.logLine("=== Setup tools: PlatformIO Core + ststm32 platform + tinyocd ===")
		a.logLine("Internet connection required. Steps that are already installed are skipped.")
		start := time.Now()

		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Minute)
		defer cancel()
		rep, err := setup.Ensure(ctx, setup.Options{
			Log:      a.logLine,
			Progress: func(text string) { a.setStatus("busy", "Setup tools — "+text) },
		})
		a.setupSig.Set(false)

		// Re-discover the tools even after a failure: completed steps stay
		// installed and can be used right away.
		paths := tools.Discover()
		a.setToolPaths(paths)

		if err != nil {
			a.endBusy()
			a.logLine("=== Tool setup failed ===")
			a.logLine("PlatformIO: " + orMissing(paths.PIO, "not found"))
			a.logLine("tinyocd:    " + orMissing(paths.TinyOCD, "not found"))
			msg := fmt.Sprintf("Tool setup failed — %v. Click Setup tools again to retry; finished steps are skipped.", err)
			a.warn(msg)
			return
		}

		secs := time.Since(start).Seconds()
		a.logLine("")
		a.logToolPaths(paths)
		var msg string
		if rep.Needed() {
			installed := strings.Join(rep.Installed(), ", ")
			msg = fmt.Sprintf("Tools installed: %s — ready to Compile & Flash (%.0f s).", installed, secs)
		} else {
			msg = "All tools are already installed — nothing to download."
		}
		a.logLine("=== " + msg + " ===")
		a.endBusy()
		a.setStatus("ok", msg)

		// Let deviceLoop re-check the probe/target with the freshly
		// discovered tinyocd.
		select {
		case a.detectCh <- true:
		default:
		}
	}()
}

// ---- device polling (ST-Link discovery + target info) --------------------

// deviceLoop watches the USB registry for ST-Links and, whenever a probe
// is present, asks tinyocd which chip is attached. It retries a failed
// target check every few seconds so plugging the board in later turns the
// status green without any user action.
func (a *App) deviceLoop() {
	ticker := time.NewTicker(1200 * time.Millisecond)
	defer ticker.Stop()

	var (
		lastKey   string
		found     []probe.Probe
		infoRun   bool
		infoDone  chan runner.TargetInfo
		infoKey   string
		verbose   bool
		needInfo  bool
		lastRun   time.Time
		lastState string
	)

	for {
		select {
		case <-ticker.C:
		case <-a.detectCh:
			verbose = true
			needInfo = true
		}

		// 1. Scan USB for ST-Links.
		cur := probe.Discover()
		key := probe.Key(cur)
		if key != lastKey {
			wasFound := len(found) > 0
			found = cur
			lastKey = key
			needInfo = len(cur) > 0
			lastState = ""
			if len(cur) == 0 {
				a.probeFoundSig.Set(false)
				a.probeTitleSig.Set("")
				a.probeSerialSig.Set("")
				a.probeDriverSig.Set("")
				a.infoBusySig.Set(false)
				a.targetSig.Set(TargetStatus{})
				if wasFound {
					a.logLine("ST-Link disconnected.")
				} else if verbose {
					a.logLine("No ST-Link found on USB. Plug in the probe and try again.")
				}
			} else {
				p := cur[0]
				a.probeFoundSig.Set(true)
				a.probeTitleSig.Set(p.Name)
				a.probeSerialSig.Set(p.Serial)
				a.probeDriverSig.Set(p.Driver)
				a.targetSig.Set(TargetStatus{})
				a.infoBusySig.Set(false)
				desc := p.Name
				if p.Serial != "" {
					desc += " (serial " + p.Serial + ")"
				}
				if p.Detail != "" {
					desc += " — " + p.Detail
				}
				if wasFound {
					a.logLine("ST-Link changed: " + desc)
				} else {
					a.logLine("ST-Link detected: " + desc)
				}
				if len(cur) > 1 {
					a.logLine(fmt.Sprintf("Note: %d ST-Link probes found — using %s.", len(cur), p.Label()))
				}
			}
		}

		// 2. Collect a finished target check.
		if infoRun {
			select {
			case info := <-infoDone:
				infoRun = false
				a.infoBusySig.Set(false)
				if verbose {
					verbose = false
					for _, ln := range info.Lines {
						a.logLine("  " + ln)
					}
				}
				if len(found) == 0 || infoKey != lastKey {
					// The probe went away or changed while tinyocd ran;
					// the result is stale.
					if len(found) > 0 {
						needInfo = true
					}
				} else {
					st := targetFromInfo(info)
					a.targetSig.Set(st)
					if st.State != lastState {
						lastState = st.State
						switch st.State {
						case "ok":
							a.logLine("Target: " + targetOneLine(st))
						case "driver":
							if a.probeDriverSig.Get() != "" {
								a.logLine("tinyocd cannot open the ST-Link: " + st.Error)
							}
						case "no-target":
							a.logLine("Target check failed: " + st.Error)
						}
					}
				}
			default:
			}
		}

		// 3. Start a target check when one is due.
		if !infoRun && len(found) > 0 && !a.busy.Load() {
			var start bool
			if verbose {
				start = true
			} else {
				noDriver := found[0].Driver == ""
				switch {
				case needInfo:
					start = true
				case lastState == "ok" || lastState == "no-tool":
					start = false
				case lastState == "driver" && noDriver:
					// Nothing changes until Windows binds a driver (the
					// probe key changes then) or the user presses Detect.
					start = false
				default: // "", "driver", "no-target"
					start = time.Since(lastRun) >= 4*time.Second
				}
			}
			if start {
				needInfo = false
				tinyocd := a.toolPaths().TinyOCD
				if tinyocd == "" {
					if lastState != "no-tool" || verbose {
						a.logLine("tinyocd was not found — cannot query the probe/target. Click \"Setup tools\" to install it.")
					}
					verbose = false
					lastState = "no-tool"
					a.targetSig.Set(TargetStatus{State: "no-tool"})
				} else if found[0].Driver == "" {
					// No Windows driver is bound to the probe: libusb
					// cannot open it, so skip tinyocd and point at the
					// Install drivers button instead.
					if lastState != "driver" || verbose {
						a.logLine("ST-Link is on USB, but Windows has no driver bound to it — click \"Install drivers\" to install ST's WinUSB driver (STSW-LINK009).")
					}
					verbose = false
					lastState = "driver"
					lastRun = time.Now()
					a.targetSig.Set(TargetStatus{State: "driver"})
				} else {
					infoRun = true
					infoKey = lastKey
					lastRun = time.Now()
					a.infoBusySig.Set(true)
					ch := make(chan runner.TargetInfo, 1)
					infoDone = ch
					go func() {
						ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
						defer cancel()
						ch <- runner.QueryTarget(ctx, tinyocd)
					}()
				}
			}
		}
	}
}

func targetFromInfo(info runner.TargetInfo) TargetStatus {
	st := TargetStatus{
		Probe:      info.ProbeName,
		Chip:       info.Chip,
		FlashBytes: info.FlashBytes,
		Voltage:    info.Voltage,
		Locked:     info.Locked,
		Error:      info.ErrorLine,
	}
	switch {
	case info.OK:
		st.State = "ok"
	case info.NoProbe:
		st.State = "driver"
	default:
		st.State = "no-target"
	}
	return st
}

func targetOneLine(st TargetStatus) string {
	var parts []string
	if st.Probe != "" {
		parts = append(parts, st.Probe)
	}
	if st.Chip != "" {
		c := st.Chip
		if st.FlashBytes > 0 {
			c += fmt.Sprintf(" (%d bytes flash)", st.FlashBytes)
		}
		parts = append(parts, c)
	}
	if st.Voltage != "" {
		parts = append(parts, "target voltage "+st.Voltage)
	}
	if st.Locked {
		parts = append(parts, "read protection ON (locked)")
	}
	return strings.Join(parts, " · ")
}

// ---- message helpers -----------------------------------------------------

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// firstError picks the most useful compile error line out of the output.
func firstError(lines []string, err error) string {
	for _, ln := range lines {
		l := strings.TrimSpace(ln)
		low := strings.ToLower(l)
		if strings.Contains(low, "fatal error") || strings.Contains(low, " error:") ||
			strings.HasPrefix(low, "error:") || strings.HasPrefix(low, "*** [") {
			return truncate(l, 180)
		}
	}
	if err != nil {
		return truncate(err.Error(), 180)
	}
	return "see the console for details"
}

// flashFailure turns tinyocd output into an actionable status message.
func flashFailure(output string) string {
	low := strings.ToLower(output)
	switch {
	case strings.Contains(low, "no programmer found"):
		return "Flash failed — no ST-Link found. Plug in the ST-Link and make sure its USB driver is installed."
	case strings.Contains(low, "tinyocd not found"):
		return "Flash failed — tinyocd was not found (check tools\\tinyocd.path or set PY32_TINYOCD)."
	case strings.Contains(low, "read protected") || strings.Contains(low, "chip is locked"):
		return "Flash failed — the chip is read-protected. Unlock it first (tinyocd -u erases the chip)."
	case strings.Contains(low, "no response from target") || strings.Contains(low, "swd wait timeout") ||
		strings.Contains(low, "swd fault") || strings.Contains(low, "lost connection to target") ||
		strings.Contains(low, "did not halt"):
		return "Flash failed — the ST-Link is connected but the chip did not respond. Check SWD wiring (SWDIO=PB6, SWCLK=PA2, NRST=PC0, GND, 3V3) and that the board is powered."
	case strings.Contains(low, "access denied") || strings.Contains(low, "no backend"):
		return "Flash failed — the ST-Link could not be opened. Check its USB driver (WinUSB) and close other tools using the probe."
	}
	for _, ln := range strings.Split(output, "\n") {
		s := strings.TrimSpace(ln)
		if strings.HasPrefix(s, "ERROR:") {
			return "Flash failed — " + truncate(strings.TrimSpace(strings.TrimPrefix(s, "ERROR:")), 160)
		}
	}
	return "Flash failed — see the console for details."
}
