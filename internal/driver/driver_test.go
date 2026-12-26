package driver

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDecode(t *testing.T) {
	cases := []struct {
		code                              uint32
		installed, stored, failed, reboot bool
	}{
		{0x00000000, false, false, false, false},
		{0x00000001, true, false, false, false},
		{0x40000001, true, false, false, true},
		{0x00000100, false, true, false, false},
		{0x80010000, false, false, true, false},
		{0xC0010001, true, false, true, true},
	}
	for _, c := range cases {
		got := Decode(c.code)
		if got.Installed != c.installed || got.Stored != c.stored || got.Failed != c.failed || got.Reboot != c.reboot {
			t.Errorf("Decode(0x%08X) = %+v, want installed=%v stored=%v failed=%v reboot=%v",
				c.code, got, c.installed, c.stored, c.failed, c.reboot)
		}
	}
}

func TestExtract(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)

	exe, err := Extract()
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if want := filepath.Join(dir, "Py32Studio", "stlink-driver", "dpinst_amd64.exe"); exe != want {
		t.Errorf("exe = %q, want %q", exe, want)
	}
	files := []string{
		"dpinst_amd64.exe",
		"stlink_dbg_winusb.inf",
		"stlinkdbgwinusb_x64.cat",
		"stlinkdbgwinusb_x86.cat",
		"amd64/winusbcoinstaller2.dll",
		"amd64/WdfCoInstaller01009.dll",
	}
	for _, rel := range files {
		st, err := os.Stat(filepath.Join(dir, "Py32Studio", "stlink-driver", filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			continue
		}
		if st.Size() == 0 {
			t.Errorf("%s is empty", rel)
		}
	}
	inf, err := os.ReadFile(filepath.Join(dir, "Py32Studio", "stlink-driver", "stlink_dbg_winusb.inf"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "USB\\VID_0483&PID_3748"; !contains(string(inf), want) {
		t.Errorf("INF does not mention %s", want)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
