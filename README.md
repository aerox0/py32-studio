# PY32 Studio

Desktop app for the Puya **PY32F002B** (24 KB flash, 3 KB RAM, Cortex-M0+),
targeting the EmbedFire `PY32F002BF15U6TR` core board (same chip as `PY32F002BF15P6TU`).

PY32 Studio is a native Windows GUI (MyGo, no browser engine): create a ready-to-flash
PlatformIO project, open it in VS Code, then **Compile**, **Compile & Flash**,
**Flash Only** or **Clean** from one window. It also watches for an ST-Link on USB
and shows the probe and target chip status.

<p align="center">
  <img src="docs/main-window.png" alt="PY32 Studio main window with an ST-Link V2 and PY32F002B board detected" width="820">
  <br>
  <em>The main window: ST-Link V2 and PY32F002B detected, Blink project ready.</em>
</p>

<p align="center">
  <img src="docs/flash-success.png" alt="Compile &amp; Flash result: Flash OK — 3212 bytes written and verified" width="820">
  <br>
  <em>Compile &amp; Flash: builds, erases, writes and verifies the chip in one click.</em>
</p>

## Quick start — step by step

1. **Wire the board.** Connect the ST-Link V2 to the board's SWD header (J4):
   `1=3V3, 2=PC0/NRST, 3=PA2/SWCLK, 4=PB6/SWDIO, 5=GND`, then plug the ST-Link
   into a USB port.
2. **Start the app.** Double-click `project\py32studio.exe`. Within a couple of
   seconds the strip at the top turns green: `ST-Link · PY32F002B`, with chip,
   flash size and target voltage.
   - Strip says **driver not installed** or **cannot open probe**? Click
     **Install drivers** and accept the UAC and driver prompts — see
     [Install drivers button](#install-drivers-button).
   - Strip says **tinyocd missing**, or PlatformIO is missing? Click
     **Setup tools** and wait for "Tools installed" (needs internet once) — see
     [Setup tools button](#setup-tools-button).
3. **Create a project.** Under **New Project** type a name (for example `Blink`),
   pick the parent folder with **Browse…**, keep *Start with the blink example*
   checked and click **Create Project**. It appears under **Current Project**.
   Already have a project? Click **Open Folder…** instead.
4. **Edit the code (optional).** Click **Open in VSCode**, change `src\main.c`,
   save the file.
5. **Build and flash.** Click **Compile & Flash** and wait for the green status row
   `Flash OK — 3212 bytes written and verified`. The board is now running your
   firmware. **Compile** builds without flashing, **Flash Only** reflashes the last
   build, **Clean** deletes the build output.
6. **Read the console.** It follows the newest output while you are at the bottom.
   Scroll up to read older lines — it stays there, even while a build is still
   running. Scroll back to the bottom and it follows new output again. **Clear**
   empties the console.

## Run the app

```
project\py32studio.exe
```

Just double-click it. Everything it needs is already installed on this PC. On
another PC the single `py32studio.exe` is enough too: click **Setup tools** in
the device strip once (needs internet) and it downloads PlatformIO, the ARM
toolchain and tinyocd by itself — see [Setup tools button](#setup-tools-button).

## What the window does

| Area | What it does |
| --- | --- |
| Device strip (top) | Polls USB every ~1.2 s for an ST-Link V2 / V2-1 / V3. When one is present it runs `tinyocd -p stlink` to read the target chip, flash size, target voltage and read protection. `Detect` re-checks immediately. `Install drivers` installs ST's ST-Link USB (WinUSB) driver — see below. `Setup tools` downloads and installs PlatformIO + the ARM toolchain + tinyocd on a fresh PC — see below. |
| New Project | Project name, parent folder (`Browse…`), blink or blank template, `Create Project`. The project is created in `<folder>\<name>`; an existing non-empty folder is never overwritten. |
| Current Project | The active project folder; `Open Folder…` picks an existing one; `Open in VSCode` launches VS Code on it (`code <folder>`). |
| Compile | `pio run` — builds `.pio\build\py32f002b\firmware.bin` and shows Flash / RAM usage. |
| Compile & Flash | `pio run -t upload` — builds, then runs `tools\flash.cmd` -> `tinyocd -p stlink -f firmware.bin` (chip erase, write, verify). |
| Flash Only | Flashes the existing `firmware.bin` with tinyocd, without rebuilding. |
| Clean | `pio run -t clean` — removes `.pio\build\py32f002b`. |
| Status row | One-line result of the last action (green = ok, red = error, blue = working). |
| Console | Full live output of PlatformIO / tinyocd. Follows new output while you are at the bottom; scroll up to read older lines (it stops following, even during a build), scroll back to the bottom to follow again. `Clear` empties it. |

The last used project and destination folder are remembered in
`%LOCALAPPDATA%\Py32Studio\settings.json`.

### Device status meanings

| Status | Meaning |
| --- | --- |
| No ST-Link detected | No `VID_0483` ST-Link on USB yet. |
| ST-Link detected — checking target… | Probe found, tinyocd is querying the chip. |
| ST-Link · PY32F002Bx… | Probe works and the target chip answered. |
| ST-Link found — no target response | Probe works, chip does not answer: check SWD wiring and target power. |
| ST-Link found — driver not installed | ST-Link is on USB but Windows has no driver bound to it. Click **Install drivers** in the strip (see below). |
| ST-Link found — cannot open probe | A driver is present but tinyocd cannot open the probe: close other ST-Link tools (STM32CubeProgrammer, ST-Link Utility, Keil), then press Detect — or click **Install drivers** to switch the probe to WinUSB. |
| ST-Link found — tinyocd missing | tinyocd was not found. Click **Setup tools** to install it. |

Wiring for the EmbedFire core board (SWD header J4):
`1=3V3, 2=PC0/NRST, 3=PA2/SWCLK, 4=PB6/SWDIO, 5=GND`.

### Install drivers button

`Install drivers` in the device strip installs ST's ST-Link USB driver
(STSW-LINK009, `stlink_dbg_winusb.inf` + WinUSB co-installers). The package
is embedded in `py32studio.exe` (taken unmodified from
`ST-LINK-V2\ST-LINK V2`), so no internet or extra files are needed:

1. The app unpacks the package to `%LOCALAPPDATA%\Py32Studio\stlink-driver`.
2. It starts `dpinst_amd64.exe /SW /SE` elevated — Windows asks for
   administrator rights (UAC, click **Yes**).
3. Windows may ask **"Would you like to install this device software?"** for
   *STMicroelectronics* — click **Install**. (This prompt is why the installer
   is not run in silent mode: ST's catalog is signed but its publisher
   certificate is not in the Trusted Publishers store until you accept it.)
4. dpinst finishes (exit code `0x00000001` = installed on the device,
   `0x00000100` = stored, will apply when a probe is plugged in), the app
   re-checks the probe automatically and the strip turns green.

It works without an ST-Link plugged in too (the driver is stored and applied
on plug-in). Needs admin rights; if the UAC prompt is declined the status row
says so. The driver installs as WinUSB for ST-Link V2 (`PID_3748`) and V2-1
(`PID_374A/374B`); ST-Link V3 uses the driver Windows ships.

### Setup tools button

`Setup tools` in the device strip turns a fresh Windows PC that only has
`py32studio.exe` into a working build & flash machine. It needs internet access
(the first run downloads several hundred MB, ~1 GB on disk) and **no**
administrator rights — everything goes into the user profile. Each step is
skipped when it is already installed, so the button doubles as a repair /
"finish the interrupted setup" action:

1. **PlatformIO Core** — if `%USERPROFILE%\.platformio\penv\Scripts\platformio.exe`
   is missing, the app downloads PlatformIO's own portable Python 3.11
   (`python-portable` from the PlatformIO registry, checksum verified) into
   `%USERPROFILE%\.platformio\python3` and runs PlatformIO's official installer
   script (`get-platformio.py`, embedded in the exe) with it. That creates the
   `penv` and pip-installs PlatformIO Core — the same layout the PlatformIO
   VS Code extension uses.
2. **ststm32 platform + ARM GCC toolchain** — if `%USERPROFILE%\.platformio\platforms\ststm32`
   is missing, it runs `pio pkg install --global --platform platformio/ststm32`.
3. **tinyocd** — if no tinyocd is found, it creates the private virtual
   environment `%LOCALAPPDATA%\Py32Studio\tinyocd-venv` with the portable Python
   and runs `pip install tinyocd` in it.

The console shows every line of the installers (download milestones, pip and
PlatformIO output); the status row shows the current step. The button reads
`Setting up…` and all other buttons are disabled while it runs (45-minute
safety timeout). Afterwards the tool paths are re-discovered without a restart,
the probe is re-checked, and the status row reports one of:

- `Tools installed: PlatformIO Core, ststm32 platform + ARM toolchain, tinyocd — ready to Compile & Flash (N s).`
- `All tools are already installed — nothing to download.`
- `Tool setup failed — … Click Setup tools again to retry; finished steps are skipped.`

The app finds the tools in the same places it always does, so `PY32_PIO`,
`PY32_TINYOCD`, `PLATFORMIO_CORE_DIR` and `LOCALAPPDATA` keep working as
overrides. To exercise the whole fresh-PC path headlessly there is an opt-in
integration test (downloads ~500 MB, builds a generated Blink project and
flashes the attached board):

```powershell
cd project
$env:PY32_SETUP_TEST_ROOT = "$env:TEMP\py32setup-test"
go test ./internal/setup -run TestEnsureFreshPC -v -timeout 60m
```

## What a generated project is

A self-contained, standard PlatformIO project that builds and flashes:

- `platform = ststm32` (only used for the ARM GCC toolchain + build machinery)
- custom board definition `boards/py32f002b.json` (Cortex-M0+, 24 KB flash, 3 KB RAM)
- `framework =` empty (bare metal) with the Puya PY32F002B HAL + CMSIS copied into `src/`
- Puya linker script `py32f002bx5.ld` and GCC startup `src/startup_py32f002bxx.s`
- `src/main.c` blink example (LED2 on PA1, active low) or blank template
- `tools/flash.cmd`: `pio run -t upload` -> `tinyocd -p stlink -f firmware.bin` (erase + write + verify)
- `.vscode/extensions.json` recommending the PlatformIO IDE extension

Open the generated folder in VS Code and the PlatformIO Build / Upload buttons work
as-is; the GUI simply calls the same `pio run` / `pio run -t upload` commands.
Edit `src\main.c` in VS Code, save, then press **Compile & Flash** in PY32 Studio.

## Requirements

On this PC everything is already set up. On a new PC, **Setup tools** installs
the first three rows automatically; VS Code is optional (only for editing).

| Component | Location |
| --- | --- |
| PlatformIO Core 6.2.0 | `%USERPROFILE%\.platformio\penv\Scripts\platformio.exe` |
| Platform `ststm32` 20.1.0 + `toolchain-gccarmnoneeabi` 7.2.1 | `%USERPROFILE%\.platformio` |
| tinyocd 1.2.0 (ST-Link flasher) | `%LOCALAPPDATA%\Py32Studio\tinyocd-venv\Scripts\tinyocd.exe` |
| VS Code | `%LOCALAPPDATA%\Programs\Microsoft VS Code\Code.exe` |
| Go 1.27 | on PATH (mise) |

Overrides: `PY32_PIO`, `PY32_TINYOCD`, `PY32_VSCODE` point the app at other tool copies.

## Generate a project from the command line (optional)

```powershell
cd project
go run ./cmd/py32gen -name Blink
go run ./cmd/py32gen -name MyApp -dest D:\Electronics -template blank
go run ./cmd/py32gen -h
```

Flags:

- `-name`  project name / folder name (default `Blink`)
- `-dest`  parent folder (default `%USERPROFILE%\Documents\PY32Projects`)
- `-template` `blink` (default) or `blank`

The generator refuses to overwrite a non-empty folder.

## Build the app yourself

```powershell
cd project
go build -ldflags "-H=windowsgui" -o py32studio.exe .
```

`-H=windowsgui` builds a GUI-subsystem binary so no console window opens behind the app.
`go vet ./...` and `go build ./...` also work without the flag for debugging (console logs).

## Layout

```
project/
  main.go                          app entry: MyGo window
  app.go                           state, actions (create/compile/flash/clean/setup), ST-Link + target polling
  view.go                          native UI tree (header, device strip, project card, buttons, console)
  console.go                       console follow-end scrolling (stops when scrolled up, resumes at the bottom)
  settings.go                      %LOCALAPPDATA%\Py32Studio\settings.json
  docs/                            README screenshots
  cmd/py32gen/main.go              CLI generator
  internal/project/generator.go    Generate(), templates for platformio.ini, main.c, flash.cmd, README
  internal/project/assets/project/ embedded copy of the Puya SDK subset (HAL, CMSIS, startup, ld)
  internal/probe/                  ST-Link discovery from the Windows USB registry (VID_0483&PID_...)
  internal/driver/                 embedded STSW-LINK009 WinUSB driver, elevated dpinst runner
  internal/setup/                  "Setup tools": portable Python, get-platformio.py, ststm32 platform, tinyocd venv
  internal/tools/                  locate PlatformIO / tinyocd / VS Code; hidden-window child processes
  internal/runner/                 run pio & tinyocd, stream output, parse usage / errors
  py32studio.exe                   built GUI (double-click this)
```

## Roadmap

1. [x] Prove PlatformIO build with custom board + Puya SDK
2. [x] Set up PlatformIO platform/toolchain and tinyocd
3. [x] Project generator (`internal/project`, `cmd/py32gen`)
4. [x] MyGo native-UI app: New/Open project, live ST-Link discovery, Compile / Compile & Flash, log console, Install drivers button
5. [x] Setup tools button: one-click PlatformIO + ststm32/ARM toolchain + tinyocd install on a fresh PC
