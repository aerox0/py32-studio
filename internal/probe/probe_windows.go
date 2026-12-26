//go:build windows

package probe

import (
	"sort"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const usbEnumPath = `SYSTEM\CurrentControlSet\Enum\USB`

// Discover lists the ST-Link probes currently present on USB by reading
// the Windows device registry (no driver or admin rights needed).
//
// ST-Link devices show up as VID_0483&PID_xxxx. Composite probes such as
// the ST-Link V2-1 also have VID_0483&PID_xxxx&MI_xx interface keys; the
// plain device keys are read first and the interface keys are only used
// for product ids that do not have a plain key.
func Discover() []Probe {
	root, err := registry.OpenKey(registry.LOCAL_MACHINE, usbEnumPath, registry.READ)
	if err != nil {
		return nil
	}
	defer root.Close()

	names, err := root.ReadSubKeyNames(-1)
	if err != nil {
		return nil
	}

	var plain, interfaces []string
	for _, name := range names {
		up := strings.ToUpper(name)
		if !strings.HasPrefix(up, "VID_0483&PID_") {
			continue
		}
		rest := up[len("VID_0483&PID_"):]
		if len(rest) < 4 {
			continue
		}
		if _, ok := NameForPID(rest[:4]); !ok {
			continue
		}
		if strings.HasPrefix(rest[4:], "&MI_") {
			interfaces = append(interfaces, name)
		} else {
			plain = append(plain, name)
		}
	}
	sort.Strings(plain)
	sort.Strings(interfaces)

	seen := map[string]bool{}    // key + "\x00" + serial
	seenPID := map[string]bool{} // product ids with a plain key
	var out []Probe

	read := func(keyNames []string, markPID bool) {
		for _, name := range keyNames {
			up := strings.ToUpper(name)
			pid := strings.ToLower(up[len("VID_0483&PID_") : len("VID_0483&PID_")+4])
			if markPID {
				seenPID[pid] = true
			}
			sub, err := registry.OpenKey(root, name, registry.READ)
			if err != nil {
				continue
			}
			instances, _ := sub.ReadSubKeyNames(-1)
			sort.Strings(instances)
			for _, inst := range instances {
				ik, err := registry.OpenKey(root, name+`\`+inst, registry.READ)
				if err != nil {
					continue
				}
				friendly, _, _ := ik.GetStringValue("FriendlyName")
				desc, _, _ := ik.GetStringValue("DeviceDesc")
				service, _, _ := ik.GetStringValue("Service")
				ik.Close()

				detail := friendly
				if strings.TrimSpace(detail) == "" {
					detail = CleanDesc(desc)
				}
				// A real USB serial has no '&'; generated instance ids
				// such as "7&2d859d3b&0&4" are not useful to show.
				serial := ""
				if !strings.Contains(inst, "&") {
					serial = inst
				}
				k := name + "\x00" + serial
				if seen[k] {
					continue
				}
				seen[k] = true
				model, _ := NameForPID(pid)
				out = append(out, Probe{
					Name:   model,
					PID:    pid,
					Serial: serial,
					Detail: detail,
					Driver: service,
				})
			}
			sub.Close()
		}
	}

	read(plain, true)
	var extra []string
	for _, name := range interfaces {
		up := strings.ToUpper(name)
		pid := strings.ToLower(up[len("VID_0483&PID_") : len("VID_0483&PID_")+4])
		if !seenPID[pid] {
			extra = append(extra, name)
		}
	}
	read(extra, false)

	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].Serial < out[j].Serial
	})
	return out
}
