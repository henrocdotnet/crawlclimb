// Package e2e drives the built crawlclimb binary as a subprocess. The
// stub-backed suite (cli_test.go) always runs; the credit-spending suite
// (live_test.go) is behind the "live" build tag.
package e2e

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// binPath is the binary built by TestMain; empty when the build was
// skipped because no Go toolchain is available.
var binPath string

func TestMain(m *testing.M) {
	if _, err := exec.LookPath("go"); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: no go toolchain on PATH, skipping")
		os.Exit(m.Run())
	}
	dir, err := os.MkdirTemp("", "crawlclimb-e2e")
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: temp dir: %v\n", err)
		os.Exit(1)
	}
	name := "crawlclimb"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	build := exec.Command("go", "build", "-o", path, ".")
	build.Dir = ".." // module root
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: build failed: %v\n%s", err, out)
		_ = os.RemoveAll(dir)
		os.Exit(1)
	}
	binPath = path
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// requireBinary skips a test when TestMain could not build the binary.
func requireBinary(t *testing.T) {
	t.Helper()
	if binPath == "" {
		t.Skip("no go toolchain on PATH; crawlclimb was not built")
	}
}

// run executes the binary with a clean environment (only PATH and HOME
// plus env) and returns stdout, stderr and the exit code. stdin is wired
// to a pipe only when non-empty, so commands that read RIDs from stdin
// see a terminal-like /dev/null otherwise.
func run(t *testing.T, env map[string]string, stdin string, args ...string) (string, string, int) {
	t.Helper()
	return runIn(t, "", env, stdin, args...)
}

// runIn is run with an explicit working directory ("" = the test's).
// mustRun runs the binary and fails the test unless it exits 0, naming
// step in the failure. It returns stdout.
func mustRun(t *testing.T, env map[string]string, stdin, step string, args ...string) string {
	t.Helper()
	stdout, stderr, code := run(t, env, stdin, args...)
	if code != 0 {
		t.Fatalf("%s: exit = %d, stderr = %q", step, code, stderr)
	}
	return stdout
}

func runIn(t *testing.T, dir string, env map[string]string, stdin string, args ...string) (string, string, int) {
	t.Helper()
	requireBinary(t)
	cmd := exec.Command(binPath, args...)
	cmd.Dir = dir
	cmd.Env = cleanEnv(env)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	var exitErr *exec.ExitError
	switch {
	case errors.As(err, &exitErr):
		code = exitErr.ExitCode()
	case err != nil:
		t.Fatalf("run %v: %v", args, err)
	}
	return stdout.String(), stderr.String(), code
}

// cleanEnv builds the child environment: PATH and HOME from the parent,
// everything else only from env, so a developer's real CRAWLBASE_* tokens
// never reach the stub-backed suite.
func cleanEnv(env map[string]string) []string {
	out := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
	}
	for k, v := range env {
		out = append(out, k+"="+v)
	}
	return out
}
