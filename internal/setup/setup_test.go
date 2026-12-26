package setup

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.31107.0", "1.30707.0", 1},
		{"1.30707.0", "1.31107.0", -1},
		{"1.31107.0", "1.31107.0", 0},
		{"2", "1.9.9", 1},
		{"1.2", "1.2.0", 0},
		{"1.2.1", "1.2", 1},
	}
	for _, c := range cases {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestSelectPythonSource(t *testing.T) {
	const jsonBody = `{
	  "versions": [
	    {"name": "1.30707.0", "files": [
	      {"name": "old-win.tar.gz", "size": 10, "system": ["windows_amd64", "windows_arm64"],
	       "download_url": "https://example.test/old.tar.gz", "checksum": {"sha256": "AAAA"}}
	    ]},
	    {"name": "1.31107.0", "files": [
	      {"name": "mac.tar.gz", "size": 20, "system": ["darwin_arm64"],
	       "download_url": "https://example.test/mac.tar.gz", "checksum": {"sha256": "bbbb"}},
	      {"name": "win.tar.gz", "size": 30, "system": ["windows_amd64", "windows_arm64"],
	       "download_url": "https://example.test/win.tar.gz", "checksum": {"sha256": "CCCC"}}
	    ]},
	    {"name": "1.99999.0", "files": [
	      {"name": "linux.tar.gz", "size": 40, "system": ["linux_x86_64"],
	       "download_url": "https://example.test/linux.tar.gz", "checksum": {"sha256": "dddd"}}
	    ]}
	  ]
	}`
	var pkg registryPackage
	if err := json.Unmarshal([]byte(jsonBody), &pkg); err != nil {
		t.Fatal(err)
	}
	src, ok := selectPythonSource(pkg)
	if !ok {
		t.Fatal("selectPythonSource returned !ok")
	}
	if src.Name != "win.tar.gz" || src.URL != "https://example.test/win.tar.gz" || src.SHA256 != "cccc" || src.Size != 30 {
		t.Errorf("unexpected source: %+v", src)
	}
	if _, ok := selectPythonSource(registryPackage{}); ok {
		t.Error("empty registry should not yield a source")
	}
}

// writeTarGz builds a .tar.gz with the given entries (name, body; body "-"
// marks a directory).
func writeTarGz(t *testing.T, entries [][2]string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "test.tar.gz")
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		if e[1] == "-" {
			if err := tw.WriteHeader(&tar.Header{Name: e[0], Typeflag: tar.TypeDir, Mode: 0o755}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: e[0], Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(e[1]))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e[1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExtractTarGz(t *testing.T) {
	archive := writeTarGz(t, [][2]string{
		{"DLLs/", "-"},
		{"python.exe", "MZ fake exe"},
		{"Lib/os.py", "print('hi')"},
		{"./README.rst", "readme"},
	})
	dst := filepath.Join(t.TempDir(), "out")
	n, err := extractTarGz(archive, dst)
	if err != nil {
		t.Fatalf("extractTarGz: %v", err)
	}
	if n != 3 {
		t.Errorf("extracted %d files, want 3", n)
	}
	for rel, want := range map[string]string{
		"python.exe": "MZ fake exe",
		"Lib/os.py":  "print('hi')",
		"README.rst": "readme",
	} {
		got, err := os.ReadFile(filepath.Join(dst, filepath.FromSlash(rel)))
		if err != nil {
			t.Errorf("%s: %v", rel, err)
			continue
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", rel, got, want)
		}
	}
}

func TestExtractTarGzRejectsTraversal(t *testing.T) {
	for _, name := range []string{"../evil.txt", "a/../../evil.txt", "/abs.txt"} {
		archive := writeTarGz(t, [][2]string{{name, "bad"}})
		dst := filepath.Join(t.TempDir(), "out")
		if _, err := extractTarGz(archive, dst); err == nil {
			t.Errorf("entry %q: expected an error, got nil", name)
		}
	}
}

func TestChildEnv(t *testing.T) {
	t.Setenv("PYTHONHOME", `C:\bogus`)
	t.Setenv("PYTHONPATH", `C:\bogus`)
	env := childEnv(`C:\core`)
	joined := strings.Join(env, "\n")
	for _, want := range []string{
		"PLATFORMIO_CORE_DIR=C:\\core",
		"PYTHONUTF8=1",
		"PIP_NO_INPUT=1",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("env is missing %q", want)
		}
	}
	for _, bad := range []string{"PYTHONHOME=", "PYTHONPATH="} {
		if strings.Contains(joined, bad) {
			t.Errorf("env still contains %q: %s", bad, joined)
		}
	}
}

func TestPIOCoreDir(t *testing.T) {
	cases := map[string]string{
		`C:\Users\me\.platformio\penv\Scripts\platformio.exe`: `C:\Users\me\.platformio`,
		`C:\some\dir\platformio.exe`:                          ``,
	}
	for in, want := range cases {
		if got := pioCoreDir(in); got != want {
			t.Errorf("pioCoreDir(%q) = %q, want %q", in, got, want)
		}
	}
}
