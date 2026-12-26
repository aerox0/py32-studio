package main

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"py32studio/internal/project"
)

var (
	stRoot     = s.Of(s.Width(s.Fill), s.Height(s.Fill), s.Background(s.Palette.Background), s.Padding(18), s.Gap(12))
	stTitle    = s.Of(s.FontSize(24), s.FontWeight(s.Bold))
	stSub      = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	stCard     = s.Of(s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Radius(10), s.Padding(14), s.Gap(10))
	stLabel    = s.Of(s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted), s.LetterSpacing(0.6))
	stMono     = s.Of(s.Font("Cascadia Mono, Consolas, Courier New, monospace"), s.FontSize(12))
	stPill     = s.Of(s.Padding(6, 12), s.Radius(999), s.BorderWidth(1), s.BorderColor(s.Palette.Border), s.Background(s.Palette.Surface), s.Gap(8), s.Align(s.Center), s.NoShrink(true))
	stStrip    = s.Of(s.Width(s.Fill), s.Align(s.Center), s.Gap(10), s.Padding(10, 14), s.Radius(10), s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border))
	stFieldCap = s.Of(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
)

// view is the window's native UI tree. It runs once; the signals read
// inside bindings update the elements in place.
func (a *App) view() {
	ui.Column().Style(stRoot).Children(func() {
		a.header()
		a.deviceStrip()
		a.projectCard()
		a.actionsRow()
		a.consoleCard()
	})
}

func (a *App) header() {
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("PY32 Studio").Style(stTitle)
			ui.Text("Puya PY32F002B  ·  Cortex-M0+  ·  24 KB Flash  ·  3 KB RAM  ·  EmbedFire core board pin map").Style(stSub)
		})
		ui.Row().Style(stPill).Children(func() {
			ui.Box().Style(s.Width(9), s.Height(9), s.Radius(999), s.Background(func() s.Color { return a.dotColor() }))
			ui.Text(func() string { return a.deviceShort() }).Style(s.FontSize(12), s.FontWeight(s.Medium))
		})
	})
}

func (a *App) deviceStrip() {
	ui.Row().Style(stStrip).Children(func() {
		ui.Box().Style(s.Width(9), s.Height(9), s.Radius(999), s.NoShrink(true), s.Background(func() s.Color { return a.dotColor() }))
		ui.Column().Style(s.Grow(1), s.Gap(2)).Children(func() {
			ui.Text(func() string { return a.deviceShort() }).Style(s.FontSize(13), s.FontWeight(s.Semibold))
			ui.Text(func() string { return a.deviceDetail() }).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			ui.Button(func() string {
				if a.setupSig.Get() {
					return "Setting up…"
				}
				return "Setup tools"
			}).Tooltip("Download & install PlatformIO Core, the ststm32 platform (ARM toolchain) and tinyocd — needs internet, ~500 MB once. Already installed pieces are skipped.").
				Disabled(func() bool { return a.busySig.Get() }).
				OnClick(a.setupTools)
			ui.Button(func() string {
				if a.installingSig.Get() {
					return "Installing…"
				}
				return "Install drivers"
			}).Tooltip("Install ST's ST-Link USB (WinUSB) driver — Windows asks for administrator rights").
				Disabled(func() bool { return a.busySig.Get() }).
				OnClick(a.installDrivers)
			ui.Button("Detect").Tooltip("Scan USB for ST-Link and query the target chip").OnClick(a.detectClick)
		})
	})
}

func (a *App) projectCard() {
	ui.Column().Style(stCard).Children(func() {
		ui.Text("NEW PROJECT").Style(stLabel)

		ui.Row().Style(s.Width(s.Fill), s.Gap(10), s.Align(s.End)).Children(func() {
			ui.Column().Style(s.Width(210), s.Gap(4)).Children(func() {
				ui.Text("Name").Style(stFieldCap)
				ui.TextInput(a.nameSig).
					OnSubmit(a.createProject).
					Placeholder("Blink").
					Disabled(func() bool { return a.busySig.Get() })
			})
			ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
				ui.Text("Create in folder").Style(stFieldCap)
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.TextInput(a.destSig).
						OnSubmit(a.createProject).
						Placeholder(project.DefaultDest()).
						Disabled(func() bool { return a.busySig.Get() }).
						Style(s.Grow(1))
					ui.Button("Browse…").Disabled(func() bool { return a.busySig.Get() }).OnClick(a.browseDestDialog)
				})
			})
			ui.PrimaryButton("Create Project").Disabled(func() bool { return a.busySig.Get() }).OnClick(a.createProject)
		})

		ui.Checkbox(a.blinkSig, "Start with the blink example (LED2 on PA1 blinks every 250 ms)").
			Disabled(func() bool { return a.busySig.Get() })

		ui.Divider()

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
				ui.Text("CURRENT PROJECT").Style(stLabel)
				ui.Text(func() string {
					d := a.dirSig.Get()
					if d == "" {
						return "No project selected — create one above or open an existing folder."
					}
					return d
				}).Style(s.FontSize(13), s.SingleLine(true))
			})
			ui.Button("Open Folder…").Tooltip("Open an existing PY32 Studio / PlatformIO project folder").
				Disabled(func() bool { return a.busySig.Get() }).
				OnClick(a.openExistingDialog)
			ui.Button("Open in VSCode").Disabled(func() bool { return a.dirSig.Get() == "" }).OnClick(a.openVSCode)
		})

		ui.Text("Edit code in VS Code  →  save  →  press Compile & Flash here (or use VS Code's PlatformIO Build / Upload buttons).").
			Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
	})
}

func (a *App) actionsRow() {
	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		noProject := func() bool { return a.dirSig.Get() == "" || a.busySig.Get() }

		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(8)).Children(func() {
			ui.PrimaryButton(func() string {
				if a.busySig.Get() {
					return "Working…"
				}
				return "Compile & Flash"
			}).Disabled(noProject).OnClick(a.compileFlash)
			ui.Button("Compile").Disabled(noProject).OnClick(a.compile)
			ui.Button("Flash Only").Tooltip("Flash the existing firmware.bin without rebuilding").Disabled(noProject).OnClick(a.flashOnly)
			ui.Button("Clean").Tooltip("Remove the build output (.pio folder)").Disabled(noProject).OnClick(a.clean)
			ui.Spacer()
			ui.Text(func() string {
				u := a.usageSig.Get()
				if !u.Known {
					return ""
				}
				return u.Summary()
			}).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})

		ui.Row().Style(
			s.Width(s.Fill), s.Align(s.Center), s.Gap(8), s.Padding(8, 12), s.Radius(8),
			s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
		).Children(func() {
			ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.NoShrink(true), s.Background(func() s.Color { return a.statusColor() }))
			ui.Text(func() string { return a.statusSig.Get() }).Style(s.Grow(1), s.FontSize(13), s.FontWeight(s.Medium))
		})
	})
}

func (a *App) consoleCard() {
	ui.Column().Style(stCard, s.Grow(1), s.MinHeight(220)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
			ui.Text("CONSOLE").Style(stLabel)
			ui.Button("Clear").OnClick(a.clearLog)
		})

		area := ui.TextArea(a.logSig)
		lines := area.TrackLines()
		size := area.Size()
		area.ReadOnly(true).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(140), stMono)

		// Follow the newest output while the end of the log is showing, as
		// a terminal does. The follower stops following when the user
		// scrolls up (so older output can be read, even while a build is
		// still writing) and follows again once the end is scrolled back to.
		// Only the scroll offset is ever moved — the effect never scrolls
		// in response to the user's own scrolling.
		var follower consoleFollower
		ui.Effect(func() {
			a.logSig.Get()
			l := lines.Get()
			sz := size.Get()
			// The text view's height inside the border and padding; the
			// area is symmetric (6 DIP padding + 1 DIP border on each side).
			viewH := sz.Height - 2*l.Origin.Y
			if viewH <= 0 {
				return
			}
			maxY := l.Height() - viewH
			if y, ok := follower.update(l.ScrollY, maxY); ok {
				area.ScrollTo(0, y)
			}
		})
	})
}

// ---- device presentation helpers ----------------------------------------

func (a *App) dotColor() s.Color {
	if !a.probeFoundSig.Get() {
		return s.Palette.TextMuted
	}
	st := a.targetSig.Get()
	switch st.State {
	case "ok":
		if st.Locked {
			return s.Palette.Warning
		}
		return s.Palette.Success
	case "no-target", "no-tool":
		return s.Palette.Warning
	case "driver":
		return s.Palette.Danger
	default:
		return s.Palette.Accent
	}
}

func (a *App) deviceShort() string {
	if !a.probeFoundSig.Get() {
		return "No ST-Link detected"
	}
	st := a.targetSig.Get()
	switch st.State {
	case "ok":
		if st.Chip != "" {
			if st.Locked {
				return "ST-Link · " + st.Chip + " (locked)"
			}
			return "ST-Link · " + st.Chip
		}
		return "ST-Link connected"
	case "no-target":
		return "ST-Link found — no target response"
	case "driver":
		if a.probeDriverSig.Get() == "" {
			return "ST-Link found — driver not installed"
		}
		return "ST-Link found — cannot open probe"
	case "no-tool":
		return "ST-Link found — tinyocd missing"
	default:
		if a.infoBusySig.Get() {
			return "ST-Link detected — checking target…"
		}
		return "ST-Link detected"
	}
}

func (a *App) deviceDetail() string {
	if !a.probeFoundSig.Get() {
		return "No ST-Link on USB. Plug in an ST-Link V2 / V2-1 / V3 — it is detected automatically."
	}
	who := a.probeTitleSig.Get()
	if serial := a.probeSerialSig.Get(); serial != "" {
		who += " (serial " + serial + ")"
	}
	st := a.targetSig.Get()
	switch st.State {
	case "ok":
		parts := []string{who}
		if st.Chip != "" {
			c := st.Chip
			if st.FlashBytes > 0 {
				c += fmt.Sprintf(" · %d bytes flash", st.FlashBytes)
			}
			parts = append(parts, c)
		}
		if st.Voltage != "" {
			parts = append(parts, "target voltage "+st.Voltage)
		}
		if st.Locked {
			parts = append(parts, "read protection ON (locked)")
		} else {
			parts = append(parts, "read protection off")
		}
		return strings.Join(parts, "  ·  ")
	case "driver":
		if a.probeDriverSig.Get() == "" {
			return who + " is on USB, but Windows has no driver bound to it. Click Install drivers to install ST's WinUSB driver (administrator rights required) — the probe is re-checked automatically."
		}
		return who + " is on USB, but tinyocd could not open it (" + st.Error + "). Close other tools using the probe (STM32CubeProgrammer, ST-Link Utility, Keil), then press Detect — or click Install drivers to switch it to WinUSB."
	case "no-target":
		return who + " detected, but the chip did not respond: " + st.Error + ". Check SWD wiring: SWDIO=PB6, SWCLK=PA2, NRST=PC0, GND, 3V3 (header J4), and that the board is powered."
	case "no-tool":
		return who + " detected. tinyocd was not found, so the target cannot be checked or flashed — click Setup tools to install it (internet required)."
	default:
		if a.infoBusySig.Get() {
			return who + " detected — checking the target chip…"
		}
		return who + " detected."
	}
}

func (a *App) statusColor() s.Color {
	switch a.statusKindSig.Get() {
	case "ok":
		return s.Palette.Success
	case "error":
		return s.Palette.Danger
	case "busy":
		return s.Palette.Accent
	default:
		return s.Palette.TextMuted
	}
}
