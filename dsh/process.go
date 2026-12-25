package dsh

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// ErrNotInstalled means dsh, or the Node.js it runs on, was not found.
var ErrNotInstalled = errors.New("dsh is not installed")

// Launcher starts dsh. Exec is the real one.
type Launcher interface {
	Version(ctx context.Context, c Config) (string, error)
	// Configure writes the patch file for the next Launch, or for the dsh that
	// runs, which reads it again by itself.
	Configure(patchFile string, patch []byte) error
	Launch(ctx context.Context, c Config, patchFile string) (Process, error)
}

// Process is one running dsh.
type Process interface {
	Stdout() io.Reader
	Stderr() io.Reader
	// Track records the commands dsh is running right now. A dsh that crashes
	// leaves them behind, and by then nothing links them to it any more.
	Track()
	// Done is closed once dsh is gone and its tracked commands are cleaned up.
	Done() <-chan struct{}
	// ExitCode is valid after Done.
	ExitCode() int
	// Stop asks dsh to exit, forces it when it does not, and returns when it
	// is gone.
	Stop(ctx context.Context) error
}

// Exec runs dsh from Config.Command.
type Exec struct{}

const (
	// dsh needs about 3.1 seconds when a command ignores its first signal.
	politeSeconds = 8
	forceAfter    = (politeSeconds + 4) * time.Second
)

// watchdog owns dsh on our behalf. dsh web outlives a killed parent, so this
// script holds the read end of a pipe whose write end only we hold. The pipe
// closes when we stop dsh and also when we die in any way.
const watchdog = `
exec 3<&0 </dev/null
"$@" 3<&- &
dsh=$!
(
  while read -r _ <&3; do :; done
  kill -TERM $dsh
  n=0
  while kill -0 $dsh; do
    n=$((n+1))
    if [ $n -eq ` + tenths + ` ]; then
      # dsh runs each command in a process group of its own.
      groups=$(ps -axo pid=,ppid=,pgid= | awk -v root=$dsh -v own=$$ '
        { parent[$1]=$2; group[$1]=$3 }
        END { for (p in parent) { q=p; for (i=0; i<64 && q>1; i++) { if (q==root) { if (group[p]!=own) g[group[p]]=1; break } q=parent[q] } }
              for (x in g) print x }')
      kill -KILL $dsh
      for g in $groups; do kill -KILL -- -$g; done
    fi
    sleep 0.1
  done
) 2>/dev/null &
watcher=$!
exec 3<&-
wait $dsh
code=$?
kill $watcher 2>/dev/null
exit $code
`

const tenths = "80" // politeSeconds, counted in steps of 0.1 s

func (Exec) Version(ctx context.Context, c Config) (string, error) {
	cmd, err := c.command(ctx, "--version")
	if err != nil {
		return "", err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	out, err := cmd.Output()
	if err != nil {
		words := lastLines(stderr.String(), 5)
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 127 {
			return "", fmt.Errorf("%w: %s", ErrNotInstalled, words)
		}
		return "", fmt.Errorf("dsh --version: %w: %s", err, words)
	}
	return strings.TrimSpace(string(out)), nil
}

// Configure replaces the file in one step: dsh would drop half a patch without
// a word and go on with what it had.
func (Exec) Configure(patchFile string, patch []byte) error { return writeFile(patchFile, patch) }

func (Exec) Launch(ctx context.Context, c Config, patchFile string) (Process, error) {
	// The patch option has to come first. Behind --no-open dsh rejects it.
	dsh, err := c.command(ctx, "web", "--patch", patchFile, "--no-open", "--port", "0")
	if err != nil {
		return nil, err
	}
	args := append([]string{"-c", watchdog, "mywhale-dsh"}, dsh.Args...)
	args[3] = dsh.Path
	// Not CommandContext: ctx covers starting, the process outlives it.
	cmd := exec.Command("/bin/sh", args...)
	cmd.Dir, cmd.Env = dsh.Dir, dsh.Env
	// Its own group, so a Ctrl-C meant for us does not hit dsh first.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	p := &process{cmd: cmd, known: map[int]command{}, done: make(chan struct{})}
	if p.lifeline, err = cmd.StdinPipe(); err != nil {
		return nil, err
	}
	// os.Pipe and not StdoutPipe: Wait would close those while the last lines
	// are still unread.
	if p.stdout, cmd.Stdout, err = pipe(); err != nil {
		return nil, err
	}
	if p.stderr, cmd.Stderr, err = pipe(); err != nil {
		return nil, err
	}
	err = cmd.Start()
	cmd.Stdout.(io.Closer).Close()
	cmd.Stderr.(io.Closer).Close()
	if err != nil {
		return nil, fmt.Errorf("start dsh: %w", err)
	}
	go p.wait()
	return p, nil
}

func pipe() (io.Reader, *os.File, error) {
	r, w, err := os.Pipe()
	return r, w, err
}

// command prepares a dsh call. Even dsh --version writes to DSH_HOME, so no
// call may go out without it.
func (c Config) command(ctx context.Context, args ...string) (*exec.Cmd, error) {
	env := c.Env
	if env == nil {
		for _, kv := range os.Environ() {
			if !strings.HasPrefix(kv, "DSH_") {
				env = append(env, kv)
			}
		}
	}
	env = append(env[:len(env):len(env)], "DSH_HOME="+c.DataDir, "DSH_AGENTS_HOME="+c.RulesDir)
	argv := c.Command
	if len(argv) == 0 {
		argv = []string{"dsh"}
	}
	path, err := lookPath(argv[0], env)
	if err != nil {
		return nil, err
	}
	run := filepath.Join(c.DataDir, "run")
	for _, dir := range []string{run, c.RulesDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	cmd := exec.CommandContext(ctx, path, append(argv[1:len(argv):len(argv)], args...)...)
	cmd.Dir, cmd.Env = run, env
	return cmd, nil
}

// lookPath searches the PATH dsh will run with, not ours.
func lookPath(name string, env []string) (string, error) {
	candidates := []string{name}
	if !strings.Contains(name, "/") {
		candidates = nil
		for _, kv := range env {
			if list, ok := strings.CutPrefix(kv, "PATH="); ok {
				candidates = nil
				for _, dir := range filepath.SplitList(list) {
					candidates = append(candidates, filepath.Join(dir, name))
				}
			}
		}
	}
	for _, path := range candidates {
		if fi, err := os.Stat(path); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return path, nil
		}
	}
	return "", fmt.Errorf("%w: no executable %q", ErrNotInstalled, name)
}

type process struct {
	cmd            *exec.Cmd
	lifeline       io.Closer
	stdout, stderr io.Reader

	mu    sync.Mutex
	known map[int]command

	done chan struct{}
	code int
}

// command is one process below dsh. The start time tells it from a later
// process that was given the same pid.
type command struct {
	pid, ppid, pgid int
	started         string
}

func (p *process) Stdout() io.Reader     { return p.stdout }
func (p *process) Stderr() io.Reader     { return p.stderr }
func (p *process) Done() <-chan struct{} { return p.done }
func (p *process) ExitCode() int         { return p.code }

func (p *process) wait() {
	p.cmd.Wait()
	p.code = p.cmd.ProcessState.ExitCode()
	p.lifeline.Close()
	p.killLeftovers()
	close(p.done)
}

func (p *process) Stop(ctx context.Context) error {
	p.lifeline.Close()
	force := time.NewTimer(forceAfter)
	defer force.Stop()
	select {
	case <-p.done:
		return nil
	case <-force.C:
	case <-ctx.Done():
	}
	// The watchdog itself is stuck or the caller is out of time.
	p.Track()
	syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	<-p.done
	return ctx.Err()
}

func (p *process) Track() {
	table := processTable()
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, c := range table {
		if below(table, c.pid, p.cmd.Process.Pid) {
			p.known[c.pid] = c
		}
	}
}

// killLeftovers ends the process groups of tracked commands that are still
// there.
func (p *process) killLeftovers() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.known) == 0 {
		return
	}
	own := p.cmd.Process.Pid
	table := processTable()
	groups := map[int]bool{}
	for _, c := range p.known {
		if now, ok := table[c.pid]; ok && now.started == c.started {
			// It may have moved to its own group after it was tracked.
			c = now
			syscall.Kill(c.pid, syscall.SIGKILL)
		} else if _, led := table[c.pgid]; led {
			// Gone, and a process of a later time leads a group of that number.
			continue
		}
		// With the leader gone, a group that still has members is the old one:
		// the kernel does not reuse a group id while it is taken.
		if c.pgid != own {
			groups[c.pgid] = true
		}
	}
	for g := range groups {
		syscall.Kill(-g, syscall.SIGKILL)
	}
}

func below(table map[int]command, pid, root int) bool {
	for range table {
		if pid == root {
			return true
		}
		c, ok := table[pid]
		if !ok {
			return false
		}
		pid = c.ppid
	}
	return false
}

func processTable() map[int]command {
	cmd := exec.Command("/bin/ps", "-axo", "pid=,ppid=,pgid=,lstart=")
	cmd.Env = []string{"LC_ALL=C"}
	// An error means nothing is cleaned up, which the caller cannot improve on.
	out, _ := cmd.Output()
	table := map[int]command{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) < 4 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		pgid, _ := strconv.Atoi(f[2])
		table[pid] = command{pid: pid, ppid: ppid, pgid: pgid, started: strings.Join(f[3:], " ")}
	}
	return table
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
