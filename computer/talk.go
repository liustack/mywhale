package computer

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	// startLimit is how long macOS may take to open the helper. It took less than
	// a second when measured.
	startLimit = 15 * time.Second
	askLimit   = 30 * time.Second
)

type obj = map[string]any

// line is a connection to a helper process of our own, which ends with it.
//
// The one dsh works with is never asked. It learns of a new permission to see the
// screen only when it is started again, so a question takes a fresh process.
type line struct {
	conn net.Conn
	in   *bufio.Reader
	dir  string
	n    int
}

func (h *Helper) dial(ctx context.Context) (*line, error) {
	// Not in TMPDIR: the path of a socket may have 104 bytes, and the key takes 64.
	dir, err := os.MkdirTemp("/tmp", "mywhale-cu-")
	if err != nil {
		return nil, err
	}
	l := &line{dir: dir}
	if err := h.connect(ctx, l); err != nil {
		l.close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("computer: the helper did not start: %w", err)
	}
	return l, nil
}

func (h *Helper) connect(ctx context.Context, l *line) error {
	limit := strconv.FormatInt(startLimit.Milliseconds(), 10)
	cmd := exec.CommandContext(ctx, h.Path(), "--ensure-shared", "--runtime-key", h.key, "--runtime-directory", l.dir, "--startup-timeout-ms", limit)
	cmd.WaitDelay = time.Second
	out, failed := cmd.Output()
	if err := said(out); err != nil {
		return err
	}
	if failed != nil {
		return failed
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", filepath.Join(l.dir, h.key+".sock"))
	if err != nil {
		return err
	}
	l.conn, l.in = conn, bufio.NewReader(conn)
	// All of these are asked for. What we ask needs none of them.
	answer, err := l.send(ctx, obj{"type": "hello", "protocol": 1, "runtimeKey": h.key, "config": obj{
		"maxRequestBytes": 1 << 20, "maxResponseBytes": 16 << 20, "axTimeoutMs": 5000, "textEventIntervalMs": 0,
		"maxClickHoldMs": 1000, "screenshotTimeoutMs": 10000, "timeoutMs": askLimit.Milliseconds(), "graceMs": 1000,
		"recentActivityWindowMs": "off",
	}})
	if err != nil {
		return err
	}
	return said(answer)
}

// said reads what the helper prints when it is up, or why it is not.
func said(text []byte) error {
	var m struct{ Type, Code, Message string }
	if len(bytes.TrimSpace(text)) == 0 {
		return nil // whoever ran it knows more
	}
	if err := json.Unmarshal(text, &m); err != nil {
		return fmt.Errorf("it said %q", text)
	}
	switch m.Type {
	case "ready":
		return nil
	case "error":
		return &Refusal{Code: m.Code, Message: m.Message}
	}
	return fmt.Errorf("it said %q", text)
}

// Refusal is an error the helper gave.
type Refusal struct{ Code, Message string }

func (e *Refusal) Error() string { return "computer: " + e.Code + ": " + e.Message }

func (l *line) send(ctx context.Context, m obj) ([]byte, error) {
	text, err := json.Marshal(m)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { l.conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	_, err = l.conn.Write(append(text, '\n'))
	var answer []byte
	if err == nil {
		answer, err = l.in.ReadBytes('\n')
	}
	if err != nil && ctx.Err() != nil {
		err = ctx.Err()
	}
	return answer, err
}

func (l *line) ask(ctx context.Context, method string, params obj, result any) error {
	l.n++
	id := strconv.Itoa(l.n)
	text, err := l.send(ctx, obj{"id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	var m struct {
		ID     string
		Result json.RawMessage
		Error  *Refusal
	}
	if err := json.Unmarshal(text, &m); err != nil {
		return err
	}
	switch {
	case m.Error != nil:
		return m.Error
	case m.ID != id || m.Result == nil:
		return fmt.Errorf("computer: %s was answered with %q", method, text)
	}
	return json.Unmarshal(m.Result, result)
}

func (l *line) close() {
	if l.conn != nil {
		l.conn.Close()
	}
	os.RemoveAll(l.dir)
}

// Access asks what the helper may do as of now.
func (h *Helper) Access(ctx context.Context) (Access, error) {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	l, err := h.dial(ctx)
	if err != nil {
		return Access{}, err
	}
	defer l.close()
	var got struct {
		AccessibilityScope Scope
		ScreenRecording    *bool
	}
	if err := l.ask(ctx, "permissionStatus", obj{}, &got); err != nil {
		return Access{}, err
	}
	switch got.AccessibilityScope {
	case All, Some, None:
	default:
		return Access{}, fmt.Errorf("computer: the helper calls the scope %q", got.AccessibilityScope)
	}
	if got.ScreenRecording == nil {
		return Access{}, errors.New("computer: the helper does not say whether it sees the screen")
	}
	return Access{Control: got.AccessibilityScope, Screen: *got.ScreenRecording}, nil
}

// Ask has macOS ask the user, opens System Settings where the permission is given,
// and shows a card next to it. The card stays until done is called, the user puts
// it away, or the permission is there.
func (h *Helper) Ask(ctx context.Context, p Permission, g Guide) (done func(), err error) {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	l, err := h.dial(ctx)
	if err != nil {
		return nil, err
	}
	err = l.ask(ctx, "requestPermission", obj{
		"permission": p, "instruction": g.Instruction, "backLabel": g.Back, "finderLabel": g.Finder,
		"unavailableMessage": g.Moved, "settingsMessage": g.Shut, "pollIntervalMs": 1000,
	}, &struct{}{})
	if err != nil {
		l.close()
		return nil, err
	}
	return l.close, nil
}

// Called gives the bundle identifiers of the applications of that name, as the
// helper calls them. dsh asks the user about an application by its name alone.
func (h *Helper) Called(ctx context.Context, name string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	l, err := h.dial(ctx)
	if err != nil {
		return nil, err
	}
	defer l.close()
	var running []struct{ Name, BundleID string }
	if err := l.ask(ctx, "listApps", obj{}, &running); err != nil {
		return nil, err
	}
	var ids []string
	add := func(id, called string) {
		if id != "" && strings.EqualFold(called, name) && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	for _, a := range running {
		add(a.BundleID, a.Name)
	}
	// Keychain Access lies where the helper does not search, but finds it by its
	// identifier.
	for _, query := range []string{name, keychainAccess} {
		var found []struct{ ID, DisplayName, Identity string }
		if err := l.ask(ctx, "findApps", obj{"query": query, "maxAppMatches": 1000}, &found); err != nil {
			return nil, err
		}
		for _, a := range found {
			add(a.ID, a.DisplayName)
			add(a.ID, strings.TrimSuffix(filepath.Base(a.Identity), ".app"))
		}
	}
	return ids, nil
}

// Renew ends the process dsh works with, if there is one. dsh starts another one
// when it needs it, and only that one knows that the screen may be seen now.
func (h *Helper) Renew(ctx context.Context) error {
	text, err := os.ReadFile(filepath.Join("/tmp", fmt.Sprintf("dsh-cua-%d", os.Getuid()), h.key+".ready"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var ready struct{ PID int }
	if err := json.Unmarshal(text, &ready); err != nil {
		return err
	}
	// The number may belong to another program by now.
	out, err := exec.CommandContext(ctx, "/bin/ps", "-o", "comm=", "-p", strconv.Itoa(ready.PID)).Output()
	if ready.PID <= 1 || err != nil || strings.TrimSpace(string(out)) != h.Path() {
		return ctx.Err()
	}
	if err := syscall.Kill(ready.PID, syscall.SIGTERM); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}
