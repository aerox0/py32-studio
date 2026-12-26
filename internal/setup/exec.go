package setup

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"py32studio/internal/tools"
)

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

// cleanLine collapses carriage-return progress meters to their final state
// and strips ANSI colour codes.
func cleanLine(line string) string {
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		line = line[i+1:]
	}
	line = ansiRe.ReplaceAllString(line, "")
	return strings.TrimRight(line, " \t\r")
}

// runStream executes exe with args, forwarding every non-empty output line
// to log (indented by two spaces) and the child's stdin closed. The child
// window is hidden; ctx cancellation kills the process.
func runStream(ctx context.Context, dir string, env []string, log func(string), exe string, args ...string) error {
	cmd := exec.CommandContext(ctx, exe, args...)
	if dir != "" {
		cmd.Dir = dir
	}
	cmd.Env = env
	tools.HideWindow(cmd)
	cmd.WaitDelay = 15 * time.Second

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return err
	}

	var wg sync.WaitGroup
	scan := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			line := cleanLine(sc.Text())
			if strings.TrimSpace(line) == "" {
				continue
			}
			if log != nil {
				log("  " + line)
			}
		}
	}
	wg.Add(2)
	go scan(stdout)
	go scan(stderr)
	wg.Wait()

	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return fmt.Errorf("stopped: %w", ctx.Err())
	}
	if waitErr != nil {
		if ee, ok := waitErr.(*exec.ExitError); ok {
			return fmt.Errorf("%s exited with code %d after %.0f s", filepath.Base(exe), ee.ExitCode(), time.Since(start).Seconds())
		}
		return waitErr
	}
	return nil
}
