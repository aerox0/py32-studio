// Package project generates self-contained PlatformIO projects for the
// Puya PY32F002B microcontroller (24 KB flash, 3 KB RAM, Cortex-M0+).
//
// A generated project contains everything needed to build and flash:
//   - platformio.ini using platform = ststm32 only as the toolchain provider
//   - a custom board definition (boards/py32f002b.json)
//   - the Puya PY32F002B HAL, CMSIS headers, startup file and linker script
//   - src/main.c with a ready-to-run example
//   - tools/flash.cmd, which flashes through an ST-Link using tinyocd
package project

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"text/template"
)

// Version is the generator version, written into generated files.
const Version = "0.1.0"

// BoardID is the PlatformIO board id used by generated projects.
const BoardID = "py32f002b"

//go:embed all:assets
var assets embed.FS

// Options controls Generate.
type Options struct {
	// Name is the project name. It must be a valid folder name and becomes
	// the project folder name. Empty means "Blink".
	Name string
	// Dest is the folder in which the project folder is created.
	// Empty means DefaultDest().
	Dest string
	// Template is "blink" (default) or "blank".
	Template string
}

// Result describes a generated project.
type Result struct {
	Dir   string
	Files int
	Bytes int64
}

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]*$`)

// DefaultDest returns the default parent folder for generated projects.
func DefaultDest() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(".", "PY32Projects")
	}
	return filepath.Join(home, "Documents", "PY32Projects")
}

// DefaultTinyocdPath returns the standard tinyocd console script location
// created by the PY32 Studio setup. It returns "" when not applicable.
func DefaultTinyocdPath() string {
	if runtime.GOOS != "windows" {
		return ""
	}
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		return ""
	}
	return filepath.Join(base, "Py32Studio", "tinyocd-venv", "Scripts", "tinyocd.exe")
}

// Generate creates a new project folder and fills it from the embedded
// template. It refuses to overwrite a non-empty folder.
func Generate(opts Options) (Result, error) {
	name := strings.TrimSpace(opts.Name)
	if name == "" {
		name = "Blink"
	}
	if len(name) > 64 || !validName.MatchString(name) || strings.HasSuffix(name, ".") {
		return Result{}, fmt.Errorf("invalid project name %q: use letters, digits, space, '.', '_' or '-', starting with a letter or digit", name)
	}

	tmpl := strings.ToLower(strings.TrimSpace(opts.Template))
	if tmpl == "" {
		tmpl = "blink"
	}
	if tmpl != "blink" && tmpl != "blank" {
		return Result{}, fmt.Errorf("unknown template %q (use \"blink\" or \"blank\")", tmpl)
	}

	dest := strings.TrimSpace(opts.Dest)
	if dest == "" {
		dest = DefaultDest()
	}
	dest, err := filepath.Abs(dest)
	if err != nil {
		return Result{}, err
	}

	target := filepath.Join(dest, name)
	if entries, err := os.ReadDir(target); err == nil {
		if len(entries) > 0 {
			return Result{}, fmt.Errorf("folder already exists and is not empty: %s", target)
		}
	} else if !os.IsNotExist(err) {
		return Result{}, err
	}

	if err := os.MkdirAll(target, 0o755); err != nil {
		return Result{}, err
	}

	res := Result{Dir: target}

	// Copy the vendor SDK subset (HAL, CMSIS, startup, linker script).
	// assets/project mirrors the generated project layout.
	sub, err := fs.Sub(assets, "assets/project")
	if err != nil {
		return res, err
	}
	err = fs.WalkDir(sub, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == "." {
			return nil
		}
		out := filepath.Join(target, filepath.FromSlash(p))
		if d.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		data, readErr := fs.ReadFile(sub, p)
		if readErr != nil {
			return readErr
		}
		if writeErr := os.WriteFile(out, data, 0o644); writeErr != nil {
			return writeErr
		}
		res.Files++
		res.Bytes += int64(len(data))
		return nil
	})
	if err != nil {
		return res, fmt.Errorf("copy SDK: %w", err)
	}

	data := struct {
		Name    string
		Version string
		BoardID string
	}{
		Name:    name,
		Version: Version,
		BoardID: BoardID,
	}

	files := []struct {
		path string
		body string
	}{
		{"platformio.ini", mustRender("platformio.ini", platformioIni, data)},
		{"boards/py32f002b.json", boardJSON},
		{"tools/flash.cmd", flashCmd},
		{".vscode/extensions.json", extensionsJSON},
		{".gitignore", gitignore},
		{"README.md", mustRender("README.md", readmeMD, data)},
	}
	mainSource := mainBlinkC
	if tmpl == "blank" {
		mainSource = mainBlankC
	}
	files = append(files, struct {
		path string
		body string
	}{"src/main.c", mainSource})

	for _, f := range files {
		if err := writeGenerated(target, f.path, []byte(f.body)); err != nil {
			return res, fmt.Errorf("write %s: %w", f.path, err)
		}
		res.Files++
		res.Bytes += int64(len(f.body))
	}

	// Remember where tinyocd is installed so the flash hook works without
	// any environment variable. A missing tinyocd is not an error: the user
	// can still build, and flash.cmd prints instructions when flashing.
	if tc := DefaultTinyocdPath(); tc != "" {
		if st, statErr := os.Stat(tc); statErr == nil && !st.IsDir() {
			body := []byte(tc + "\r\n")
			if err := writeGenerated(target, "tools/tinyocd.path", body); err != nil {
				return res, fmt.Errorf("write tools/tinyocd.path: %w", err)
			}
			res.Files++
			res.Bytes += int64(len(body))
		}
	}

	return res, nil
}

func writeGenerated(target, rel string, body []byte) error {
	out := filepath.Join(target, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	return os.WriteFile(out, body, 0o644)
}

func mustRender(name, text string, data any) string {
	t := template.Must(template.New(name).Parse(text))
	var b strings.Builder
	if err := t.Execute(&b, data); err != nil {
		panic(err)
	}
	return b.String()
}

const platformioIni = `; PlatformIO project for Puya PY32F002B (generated by PY32 Studio {{.Version}})
; Build:  pio run
; Flash:  pio run -t upload   (uses tools/flash.cmd -> tinyocd -> ST-Link)
; VSCode: open this folder with the PlatformIO IDE extension and use its
;         Build / Upload buttons; they run these same commands.

[platformio]
default_envs = {{.BoardID}}

[env:{{.BoardID}}]
; "ststm32" is used only to get the ARM toolchain and PlatformIO build machinery.
platform = ststm32
; Custom board definition in boards/{{.BoardID}}.json (24 KB flash, 3 KB RAM, Cortex-M0+).
board = {{.BoardID}}
; No PlatformIO framework: the Puya HAL/CMSIS sources live in src/Drivers.
framework =

; Puya linker script for the 24 KB / 3 KB PY32F002Bx5.
board_build.ldscript = py32f002bx5.ld

build_flags =
  -Isrc/Inc
  -Isrc/Drivers/PY32F002B_HAL_Driver/Inc
  -Isrc/Drivers/CMSIS/Device/PY32F0xx/Include
  -Isrc/Drivers/CMSIS/Include
  -DUSE_HAL_DRIVER
  -DPY32F002Bx5
  -Wall

; Flashing goes through tools/flash.cmd (ST-Link + tinyocd, erase + write + verify).
upload_protocol = custom
upload_command = "$PROJECT_DIR/tools/flash.cmd" "$BUILD_DIR/firmware.bin"
`

const boardJSON = `{
  "build": {
    "core": "cortex-m0plus",
    "cpu": "cortex-m0plus",
    "f_cpu": "24000000L",
    "mcu": "py32f002bxx",
    "variant": "PY32F002Bxx"
  },
  "debug": {
    "openocd_target": "py32f002b"
  },
  "frameworks": [],
  "name": "Puya PY32F002B (24KB Flash, 3KB RAM)",
  "upload": {
    "maximum_ram_size": 3072,
    "maximum_size": 24576,
    "protocol": "custom"
  },
  "url": "https://www.puyasemi.com",
  "vendor": "Puya"
}
`

const flashCmd = `@echo off
setlocal EnableExtensions

rem Flash firmware.bin to a PY32F002B through an ST-Link using tinyocd.
rem Called by PlatformIO:  upload_command = "...\tools\flash.cmd" "$BUILD_DIR/firmware.bin"
rem Extra arguments are passed through to tinyocd (e.g. "tools\flash.cmd" firmware.bin -u).

set "BIN=%~1"
if "%BIN%"=="" (
  echo Usage: flash.cmd ^<firmware.bin^> [tinyocd options]
  exit /b 2
)
if not exist "%BIN%" (
  echo ERROR: firmware file not found: %BIN%
  exit /b 1
)

rem Locate tinyocd: PY32_TINYOCD env var, then tools\tinyocd.path, then default install.
set "TINYOCD=%PY32_TINYOCD%"
if not defined TINYOCD if exist "%~dp0tinyocd.path" set /p TINYOCD=<"%~dp0tinyocd.path"
if not defined TINYOCD set "TINYOCD=%LOCALAPPDATA%\Py32Studio\tinyocd-venv\Scripts\tinyocd.exe"
if not exist "%TINYOCD%" (
  echo ERROR: tinyocd not found.
  echo Install it from PY32 Studio, or set PY32_TINYOCD to the full path of tinyocd.exe
  exit /b 1
)

echo Flashing "%BIN%" through ST-Link (tinyocd)...
"%TINYOCD%" -p stlink -f "%BIN%" %2 %3 %4 %5 %6 %7 %8 %9
exit /b %ERRORLEVEL%
`

const extensionsJSON = `{
  "recommendations": [
    "platformio.platformio-ide",
    "ms-vscode.cpptools"
  ]
}
`

const gitignore = `.pio/
.vscode/.browse.c_cpp.db*
.vscode/c_cpp_properties.json
.vscode/launch.json
.vscode/ipch/
*.bak
*.map
`

const mainBlinkC = `/**
 * PY32F002B blink example (generated by PY32 Studio).
 *
 * Board: EmbedFire PY32F002BF15U6TR core board V1.1
 *   LED2 (blue, active low) : PA1   <- blinks in this example
 *   LED3 (blue, active low) : PA5
 *   LED4 (blue, active low) : PA4
 *   KEY1 (pressed = low)    : PA3
 *   KEY2 (pressed = low)    : PA0
 *   SWD  SWDIO=PB6, SWCLK=PA2, NRST=PC0  (header J4)
 *
 * Edit this file, then Build / Upload from VSCode PlatformIO or PY32 Studio.
 */
#include "main.h"

static void led_init(void)
{
  GPIO_InitTypeDef GPIO_InitStruct = {0};

  __HAL_RCC_GPIOA_CLK_ENABLE();

  /* LED is active low: drive the pin high first so the LED starts off. */
  HAL_GPIO_WritePin(GPIOA, GPIO_PIN_1, GPIO_PIN_SET);

  GPIO_InitStruct.Pin = GPIO_PIN_1;
  GPIO_InitStruct.Mode = GPIO_MODE_OUTPUT_PP;
  GPIO_InitStruct.Pull = GPIO_NOPULL;
  GPIO_InitStruct.Speed = GPIO_SPEED_FREQ_LOW;
  HAL_GPIO_Init(GPIOA, &GPIO_InitStruct);
}

int main(void)
{
  /* HAL_Init() also configures SysTick for 1 ms ticks (24 MHz HSI). */
  HAL_Init();
  led_init();

  while (1)
  {
    HAL_GPIO_TogglePin(GPIOA, GPIO_PIN_1);
    HAL_Delay(250);
  }
}
`

const mainBlankC = `/**
 * PY32F002B empty project (generated by PY32 Studio).
 *
 * Board: EmbedFire PY32F002BF15U6TR core board V1.1 pin map
 *   LED2 (active low) : PA1      LED3 : PA5      LED4 : PA4
 *   KEY1 : PA3 (pressed = low)   KEY2 : PA0
 *   SWD  SWDIO=PB6, SWCLK=PA2, NRST=PC0  (header J4)
 *
 * Edit this file, then Build / Upload from VSCode PlatformIO or PY32 Studio.
 */
#include "main.h"

int main(void)
{
  HAL_Init();

  while (1)
  {
    /* your code here */
  }
}
`

const readmeMD = `# {{.Name}}

PY32F002B project generated by PY32 Studio {{.Version}}.

- MCU: Puya PY32F002B (Cortex-M0+, 24 KB flash, 3 KB RAM, 24 MHz HSI)
- Board preset: EmbedFire PY32F002BF15U6TR core board V1.1 (same chip as PY32F002BF15P6TU)
- Framework: none (bare metal) with the Puya PY32F002B HAL + CMSIS from the vendor SDK
- Build system: PlatformIO ("platform = ststm32" only provides the ARM toolchain)

## Pin map (EmbedFire core board V1.1)

| Function | Pin |
| --- | --- |
| SWDIO | PB6 |
| SWCLK | PA2 |
| NRST | PC0 |
| LED2 (blue, active low) | PA1 |
| LED3 (blue, active low) | PA5 |
| LED4 (blue, active low) | PA4 |
| KEY1 (pressed = low) | PA3 |
| KEY2 (pressed = low) | PA0 |

SWD header J4: 1 = 3V3, 2 = PC0/NRST, 3 = PA2/SWCLK, 4 = PB6/SWDIO, 5 = GND.

## Build and flash

### VSCode (PlatformIO extension)

Open this folder in VSCode and use the PlatformIO toolbar at the bottom:

- Build (check mark): compile the project
- Upload (arrow): compile and flash through the ST-Link
- Clean: remove build output

### Command line

    pio run            # compile -> .pio\build\{{.BoardID}}\firmware.bin (and .elf)
    pio run -t upload  # compile and flash through the ST-Link
    pio run -t clean   # remove build output

If "pio" is not on PATH, use %USERPROFILE%\.platformio\penv\Scripts\platformio.exe.

## Flashing

"pio run -t upload" calls tools\flash.cmd, which runs tinyocd (-p stlink -f firmware.bin):
it auto-detects the ST-Link and the chip, erases, writes, verifies and resets.

tinyocd is looked up in this order:

1. PY32_TINYOCD environment variable (full path to tinyocd.exe)
2. tools\tinyocd.path in this project
3. %LOCALAPPDATA%\Py32Studio\tinyocd-venv\Scripts\tinyocd.exe

Wiring: SWDIO (PB6), SWCLK (PA2), GND, and 3V3 (or power the board over USB-C).
Connect NRST (PC0) as well if the chip does not respond.

## Project layout

    platformio.ini          PlatformIO configuration (board, flags, upload hook)
    boards\py32f002b.json   custom board definition (24 KB flash, 3 KB RAM)
    py32f002bx5.ld          Puya linker script
    src\main.c              your application (start here)
    src\Inc\                main.h, py32f002b_hal_conf.h, py32f002b_it.h
    src\Drivers\            Puya PY32F002B HAL + CMSIS (vendor SDK copy)
    src\startup_py32f002bxx.s  startup code (GCC)
    tools\flash.cmd         ST-Link flashing wrapper around tinyocd
`
