// Package probe discovers ST-Link USB probes attached to the machine.
package probe

import (
	"fmt"
	"strings"
)

// Probe describes one ST-Link found on USB.
type Probe struct {
	Name   string // model, e.g. "ST-Link V2-1"
	PID    string // 4 hex digits, lowercase, e.g. "374b"
	Serial string // USB serial number when the device reports one
	Detail string // friendly description, when the driver provides one
	Driver string // driver service name (Windows), e.g. "WinUSB"
}

// Label identifies the probe in one line.
func (p Probe) Label() string {
	s := p.Name
	if p.Serial != "" {
		s += " #" + p.Serial
	}
	return s
}

// stlinkPIDs are the ST-Link product ids tinyocd supports, with the
// model names it uses for them.
var stlinkPIDs = map[string]string{
	"3748": "ST-Link V2",
	"374a": "ST-Link V2-1",
	"374b": "ST-Link V2-1",
	"3752": "ST-Link V2-1",
	"374e": "ST-Link V3",
	"374f": "ST-Link V3",
	"3753": "ST-Link V3",
	"3754": "ST-Link V3",
	"3755": "ST-Link V3",
	"3757": "ST-Link V3",
}

// NameForPID returns the ST-Link model for a USB product id.
func NameForPID(pid string) (string, bool) {
	n, ok := stlinkPIDs[strings.ToLower(strings.TrimSpace(pid))]
	return n, ok
}

// Key is a stable identity of a probe list, for change detection.
func Key(probes []Probe) string {
	parts := make([]string, 0, len(probes))
	for _, p := range probes {
		parts = append(parts, fmt.Sprintf("%s:%s:%s:%s", p.PID, p.Serial, p.Detail, p.Driver))
	}
	return strings.Join(parts, "|")
}

// CleanDesc turns a Windows DeviceDesc such as
// "@usb.inf,%stlink_v2_desc%;STLink dongle" into "STLink dongle".
func CleanDesc(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "@") {
		if i := strings.LastIndex(s, ";"); i >= 0 {
			s = s[i+1:]
		}
	}
	return strings.TrimSpace(s)
}
