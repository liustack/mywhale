package dsh_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh"
)

// These tests run a shell script in place of dsh. It reports the pid of a
// command it starts the way dsh does: leading its own process group.

const commandInOwnGroup = `
start() { perl -e 'setpgrp(0,0); exec @ARGV' "$@" & }
`

func scriptConfig(t *testing.T, script string) dsh.Config {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "dsh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+commandInOwnGroup+script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := testConfig(whaleB())
	c.DataDir, c.RulesDir, c.WritableDirs = filepath.Join(dir, "data"), filepath.Join(dir, "rules"), nil
	c.Command = []string{path}
	return c
}

func launch(t *testing.T, script string) (dsh.Process, *bufio.Reader) {
	t.Helper()
	p, err := dsh.Exec{}.Launch(context.Background(), scriptConfig(t, script), "/patch.json")
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	t.Cleanup(func() { p.Stop(context.Background()) })
	return p, bufio.NewReader(p.Stdout())
}

func readPID(t *testing.T, r *bufio.Reader) int {
	t.Helper()
	line, err := r.ReadString('\n')
	if err != nil {
		t.Fatalf("read pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(line))
	if err != nil {
		t.Fatalf("read pid: %v", err)
	}
	return pid
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

// waitGone waits up to 20 seconds. A dsh deaf to TERM is killed after 80
// rounds of the watchdog's 0.1 second sleep, which take longer than 8
// seconds on a busy machine.
func waitGone(t *testing.T, pid int, what string) {
	t.Helper()
	for range 400 {
		if !alive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	syscall.Kill(pid, syscall.SIGKILL)
	t.Fatalf("%s (pid %d) is still running", what, pid)
}

func TestLaunchPassesTheIsolatedEnvironment(t *testing.T) {
	t.Setenv("DSH_PERMISSION_MODE", "danger-full-access")
	c := scriptConfig(t, `echo "$DSH_HOME|$DSH_AGENTS_HOME|$DSH_PERMISSION_MODE|$*"; pwd`)
	p, err := dsh.Exec{}.Launch(context.Background(), c, "/patch.json")
	if err != nil {
		t.Fatalf("Launch: %v", err)
	}
	out, _ := io.ReadAll(p.Stdout())
	want := fmt.Sprintf("%s|%s||web --patch /patch.json --no-open --port 0", c.DataDir, c.RulesDir)
	line, rest, _ := strings.Cut(string(out), "\n")
	if line != want {
		t.Errorf("dsh was started with %q, want %q", line, want)
	}
	if !strings.HasPrefix(rest, c.DataDir) {
		t.Errorf("work directory %q is outside DataDir %q", rest, c.DataDir)
	}
	<-p.Done()
	if p.ExitCode() != 0 {
		t.Errorf("exit code = %d, want 0", p.ExitCode())
	}
}

func TestVersionTellsMissingFromBroken(t *testing.T) {
	ctx := context.Background()
	c := scriptConfig(t, `[ "$1" = --version ] && echo 9.9.9`)
	if v, err := (dsh.Exec{}).Version(ctx, c); err != nil || v != "9.9.9" {
		t.Errorf("Version = %q, %v, want 9.9.9", v, err)
	}
	c.Command = []string{"/nowhere/dsh"}
	if _, err := (dsh.Exec{}).Version(ctx, c); !errors.Is(err, dsh.ErrNotInstalled) {
		t.Errorf("missing file: error = %v, want ErrNotInstalled", err)
	}
	c.Command, c.Env = nil, []string{"PATH=" + t.TempDir()}
	if _, err := (dsh.Exec{}).Version(ctx, c); !errors.Is(err, dsh.ErrNotInstalled) {
		t.Errorf("not on PATH: error = %v, want ErrNotInstalled", err)
	}
	c = scriptConfig(t, `echo "env: node: No such file or directory" >&2; exit 127`)
	if _, err := (dsh.Exec{}).Version(ctx, c); !errors.Is(err, dsh.ErrNotInstalled) {
		t.Errorf("node missing: error = %v, want ErrNotInstalled", err)
	}
	c = scriptConfig(t, `echo boom >&2; exit 3`)
	if _, err := (dsh.Exec{}).Version(ctx, c); err == nil || errors.Is(err, dsh.ErrNotInstalled) || !strings.Contains(err.Error(), "boom") {
		t.Errorf("broken dsh: error = %v, want its own words and not ErrNotInstalled", err)
	}
}

func TestStopLetsDSHExitOnItsOwn(t *testing.T) {
	t.Parallel()
	p, out := launch(t, `
start sleep 1000; cmd=$!
trap 'kill $cmd; echo cleaned; exit 0' TERM
echo $cmd; while :; do sleep 0.1; done`)
	cmd := readPID(t, out)
	if err := p.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	if rest, _ := io.ReadAll(out); !strings.Contains(string(rest), "cleaned") {
		t.Errorf("dsh was not given the chance to clean up, output %q", rest)
	}
	waitGone(t, cmd, "the command")
}

func TestStopForcesADeafDSHAndItsCommands(t *testing.T) {
	t.Parallel()
	p, out := launch(t, `trap '' TERM
start sleep 1000; echo $!; while :; do sleep 0.1; done`)
	cmd := readPID(t, out)
	if err := p.Stop(context.Background()); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	select {
	case <-p.Done():
	default:
		t.Error("Stop returned before dsh was gone")
	}
	waitGone(t, cmd, "the command")
}

func TestCrashLeavesNoTrackedCommandBehind(t *testing.T) {
	t.Parallel()
	p, out := launch(t, `start sh -c 'sleep 1000 & wait'; echo $!; read -r _ </dev/null; sleep 1; kill -KILL $$`)
	cmd := readPID(t, out)
	p.Track()
	select {
	case <-p.Done():
	case <-time.After(20 * time.Second):
		t.Fatal("the crash went unnoticed")
	}
	if p.ExitCode() == 0 {
		t.Error("a killed dsh reports exit code 0")
	}
	waitGone(t, cmd, "the command")
}

// Our own process can be killed without running any cleanup. The helper below
// is that process.
func TestKillingUsTakesDSHAndItsCommandsDown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, script string }{
		{"polite", `start sleep 1000; cmd=$!; trap 'kill $cmd; exit 0' TERM; echo $$; echo $cmd; while :; do sleep 0.1; done`},
		{"deaf", `trap '' TERM; start sleep 1000; echo $$; echo $!; while :; do sleep 0.1; done`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := scriptConfig(t, tc.script)
			helper := exec.Command(os.Args[0], "-test.run=^TestHelperOwner$")
			helper.Env = append(os.Environ(), "DSH_TEST_OWNER="+c.Command[0])
			pipe, err := helper.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := helper.Start(); err != nil {
				t.Fatal(err)
			}
			out := bufio.NewReader(pipe)
			fake, cmd := readPID(t, out), readPID(t, out)
			if !alive(fake) || !alive(cmd) {
				t.Fatal("the fake dsh is not running")
			}
			helper.Process.Kill()
			helper.Wait()
			waitGone(t, fake, "dsh")
			waitGone(t, cmd, "the command")
		})
	}
}

func TestHelperOwner(t *testing.T) {
	path := os.Getenv("DSH_TEST_OWNER")
	if path == "" {
		t.Skip("helper process of TestKillingUsTakesDSHAndItsCommandsDown")
	}
	c := testConfig(whaleB())
	c.DataDir, c.RulesDir = filepath.Join(filepath.Dir(path), "data"), filepath.Join(filepath.Dir(path), "rules")
	c.Command = []string{path}
	p, err := dsh.Exec{}.Launch(context.Background(), c, "/patch.json")
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(os.Stdout, p.Stdout())
}
