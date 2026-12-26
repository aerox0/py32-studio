// Package runner executes PlatformIO and tinyocd, streaming their output
// line by line and parsing the results PY32 Studio reports.
package runner

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"py32studio/internal/project"
	"py32studio/internal/tools"
)

// Usage is the memory usage PlatformIO reports after a build.
type Usage struct {
	Known                 bool
	RAMUsed, RAMTotal     int
	FlashUsed, FlashTotal int
	RAMPct, FlashPct      float64
}

// Summary renders the usage in one line, or "" when nothing is known.
func (u Usage) Summary() string {
	if !u.Known {
		return ""
	}
	return fmt.Sprintf("Flash %d/%d bytes (%.1f%%) · RAM %d/%d bytes (%.1f%%)",
		u.FlashUsed, u.FlashTotal, u.FlashPct, u.RAMUsed, u.RAMTotal, u.RAMPct)
}

// Result is the outcome of one external command.
type Result struct {
	Args       []string
	ExitCode   int
	Err        error
	Duration   time.Duration
	Output     string
	Lines      []string
	Usage      Usage
	Success    bool // exit code 0 and no [FAILED] line
	SawUpload  bool // PlatformIO reached its "Uploading ..." step
	Verified   bool // tinyocd reported "N bytes written and verified"
	FlashBytes int
}

// FirmwareBin is where PlatformIO puts the binary of a generated project.
func FirmwareBin(projectDir string) string {
	return filepath.Join(projectDir, ".pio", "build", project.BoardID, "firmware.bin")
}

var (
	usageRe     = regexp.MustCompile(`^(RAM|Flash):\s*\[[^\]]*\]\s*([0-9.]+)%\s*\(used (\d+) bytes from (\d+) bytes\)`)
	ansiRe      = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	verifiedRe  = regexp.MustCompile(`SUCCESS:\s+(\d+) bytes written and verified`)
	connectedRe = regexp.MustCompile(`^SUCCESS: Connected to (.+?)(?: with (\d+) bytes of flash)?\.?$`)
)

// childEnv returns the current environment with UTF-8 Python settings and
// the extra KEY=VALUE overrides applied.
func childEnv(extra ...string) []string {
	overrides := map[string]string{
		"PYTHONUTF8":       "1",
		"PYTHONIOENCODING": "utf-8",
		"PYTHONUNBUFFERED": "1",
	}
	for _, kv := range extra {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			overrides[strings.ToUpper(k)] = v
		}
	}
	base := os.Environ()
	out := make([]string, 0, len(base)+len(overrides))
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if _, skip := overrides[strings.ToUpper(k)]; skip {
			continue
		}
		out = append(out, kv)
	}
	for k, v := range overrides {
		out = append(out, k+"="+v)
	}
	return out
}

func cleanLine(line string) string {
	// Progress meters overwrite themselves with '\r'; keep only the last
	// state of the line.
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	line = ansiRe.ReplaceAllString(line, "")
	return strings.TrimRight(line, " \t\r")
}

// run executes exe with args, streaming stdout and stderr to onLine.
func run(ctx context.Context, dir string, env []string, onLine func(string), exe string, args ...string) Result {
	start := time.Now()
	res := Result{Args: append([]string{exe}, args...), ExitCode: -1}

	cmd := exec.CommandContext(ctx, exe, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	tools.HideWindow(cmd)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		res.Err = err
		return res
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		res.Err = err
		return res
	}
	if err := cmd.Start(); err != nil {
		res.Err = err
		res.Duration = time.Since(start)
		return res
	}

	var mu sync.Mutex
	var out strings.Builder
	var lines []string

	emit := func(raw string) {
		line := cleanLine(raw)
		if strings.TrimSpace(line) == "" {
			return
		}
		mu.Lock()
		lines = append(lines, line)
		out.WriteString(line)
		out.WriteByte('\n')
		mu.Unlock()
		if onLine != nil {
			onLine(line)
		}
	}

	var wg sync.WaitGroup
	scan := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			emit(sc.Text())
		}
	}
	wg.Add(2)
	go scan(stdout)
	go scan(stderr)
	wg.Wait()

	waitErr := cmd.Wait()
	res.Duration = time.Since(start)
	res.Err = waitErr
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	}
	mu.Lock()
	res.Output = out.String()
	res.Lines = lines
	mu.Unlock()
	classify(&res)
	return res
}

func classify(r *Result) {
	sawFailed := false
	for _, ln := range r.Lines {
		trimmed := strings.TrimSpace(ln)
		if m := usageRe.FindStringSubmatch(trimmed); m != nil {
			pct, _ := strconv.ParseFloat(m[2], 64)
			used, _ := strconv.Atoi(m[3])
			total, _ := strconv.Atoi(m[4])
			r.Usage.Known = true
			if m[1] == "RAM" {
				r.Usage.RAMPct, r.Usage.RAMUsed, r.Usage.RAMTotal = pct, used, total
			} else {
				r.Usage.FlashPct, r.Usage.FlashUsed, r.Usage.FlashTotal = pct, used, total
			}
		}
		if strings.Contains(trimmed, "[FAILED]") {
			sawFailed = true
		}
		if strings.HasPrefix(trimmed, "Uploading ") {
			r.SawUpload = true
		}
		if m := verifiedRe.FindStringSubmatch(trimmed); m != nil {
			r.Verified = true
			r.FlashBytes, _ = strconv.Atoi(m[1])
		}
	}
	r.Success = r.ExitCode == 0 && r.Err == nil && !sawFailed
}

// Build compiles the project: pio run -d <dir>.
func Build(ctx context.Context, pio, dir string, extraEnv []string, onLine func(string)) Result {
	return run(ctx, dir, childEnv(extraEnv...), onLine, pio, "run", "-d", dir)
}

// Upload compiles and flashes: pio run -d <dir> -t upload. The upload step
// runs tools\flash.cmd (tinyocd) through the project's upload_command.
func Upload(ctx context.Context, pio, dir string, extraEnv []string, onLine func(string)) Result {
	return run(ctx, dir, childEnv(extraEnv...), onLine, pio, "run", "-d", dir, "-t", "upload")
}

// Clean removes the build output: pio run -d <dir> -t clean.
func Clean(ctx context.Context, pio, dir string, extraEnv []string, onLine func(string)) Result {
	return run(ctx, dir, childEnv(extraEnv...), onLine, pio, "run", "-d", dir, "-t", "clean")
}

// FlashBin flashes an existing binary without rebuilding: tinyocd -p stlink -f <bin>.
func FlashBin(ctx context.Context, tinyocd, bin string, onLine func(string)) Result {
	return run(ctx, filepath.Dir(bin), childEnv(), onLine, tinyocd, "-p", "stlink", "-f", bin)
}

// TargetInfo is what "tinyocd -p stlink" (no action) reports about the
// attached probe and target chip.
type TargetInfo struct {
	ProbeName  string
	Voltage    string
	Chip       string
	FlashBytes int
	Locked     bool
	NoProbe    bool
	TimedOut   bool
	ErrorLine  string
	OK         bool
	Lines      []string
}

// QueryTarget queries the probe and the target chip. It does not modify
// the target: tinyocd only connects and prints probe/chip/option bytes.
func QueryTarget(ctx context.Context, tinyocd string) TargetInfo {
	res := run(ctx, "", childEnv(), nil, tinyocd, "-p", "stlink")
	ti := TargetInfo{Lines: res.Lines}
	for _, ln := range res.Lines {
		str := strings.TrimSpace(ln)
		switch {
		case strings.HasPrefix(str, "SUCCESS: Found "):
			ti.ProbeName = strings.TrimSuffix(strings.TrimPrefix(str, "SUCCESS: Found "), ".")
		case strings.HasPrefix(str, "Target voltage: "):
			ti.Voltage = strings.TrimSpace(strings.TrimPrefix(str, "Target voltage: "))
		case strings.HasPrefix(str, "SUCCESS: Connected to "):
			if m := connectedRe.FindStringSubmatch(str); m != nil {
				ti.Chip = strings.TrimSpace(m[1])
				if m[2] != "" {
					ti.FlashBytes, _ = strconv.Atoi(m[2])
				}
			}
		case strings.Contains(str, "read protected (locked)"):
			ti.Locked = true
		case strings.HasPrefix(str, "ERROR:"):
			line := strings.TrimSpace(strings.TrimPrefix(str, "ERROR:"))
			ti.ErrorLine = strings.TrimRight(line, "!")
		}
	}
	if ti.ErrorLine == "" && res.ExitCode != 0 {
		switch {
		case ctx.Err() == context.DeadlineExceeded:
			ti.TimedOut = true
			ti.ErrorLine = "timed out waiting for the probe/target"
		case res.Err != nil:
			ti.ErrorLine = res.Err.Error()
		default:
			ti.ErrorLine = "tinyocd exited with an error"
		}
	}
	if strings.Contains(strings.ToLower(ti.ErrorLine), "no programmer found") {
		ti.NoProbe = true
	}
	ti.OK = ti.Chip != "" && ti.ErrorLine == "" && res.ExitCode == 0
	return ti
}
