package connector

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Check tries the connector now: it connects the way dsh will and asks for the
// tools. What it finds is stored, a failure as Problem. The error is only for
// a check that could not be made or stored. It costs no model call and calls
// no tool.
func (s *Store) Check(ctx context.Context, id int64) (Connector, error) {
	var c Connector
	var vs []stored
	if err := s.read(ctx, func(tx *sql.Tx) (err error) {
		if c, err = get(ctx, tx, id); err != nil {
			return err
		}
		vs, err = values(ctx, tx, id)
		return err
	}); err != nil {
		return Connector{}, err
	}

	secrets, err := s.secretsOf(vs)
	var tools []Tool
	if err == nil && c.Builtin == browserKey {
		err = s.hasChrome()
	}
	if err == nil {
		tools, err = s.try(ctx, c.Definition, secrets)
	}
	problem := ""
	if err != nil {
		problem = err.Error()
		for _, secret := range secrets {
			problem = strings.ReplaceAll(problem, secret, "[secret]")
		}
		problem = cmp.Or(tidy(problem), "unknown")
	}

	list, err := json.Marshal(tools)
	if err != nil {
		return Connector{}, err
	}
	if tools == nil {
		list = []byte("[]")
	}
	// A check called off says nothing about the server, and with ctx done
	// nothing is written.
	err = s.write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE connectors SET tools = ?, checked_at = ?, problem = ? WHERE id = ? AND revision = ?`,
			string(list), s.cfg.Now().UnixMilli(), problem, id, c.revision)
		if err := affectOne(res, err, ErrChanged); err != nil {
			return err
		}
		c, err = get(ctx, tx, id)
		return err
	})
	if err != nil {
		return Connector{}, err
	}
	return c, nil
}

// try connects and lists the tools.
func (s *Store) try(ctx context.Context, d Definition, secrets map[string]string) (tools []Tool, err error) {
	limited, cancel := context.WithTimeout(ctx, s.cfg.CheckLimit)
	defer cancel()
	for i, v := range d.Values {
		if v.Secret {
			d.Values[i].Value = secrets[v.Name]
		}
	}
	var transport mcp.Transport
	said := func() string { return "" }
	if d.Transport == Stdio {
		dir, err := os.MkdirTemp("", "mywhale-check-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		cmd, err := s.command(d, dir)
		if err != nil {
			return nil, err
		}
		// Servers started through npx and the like are children of children.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		defer func() {
			if cmd.Process != nil {
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		}()
		errs := &tail{}
		cmd.Stderr, said = errs, errs.String
		transport = &mcp.CommandTransport{Command: cmd, TerminateDuration: time.Second}
	} else {
		transport = &mcp.StreamableClientTransport{Endpoint: d.URL, MaxRetries: -1, DisableStandaloneSSE: true, HTTPClient: &http.Client{
			Transport: withHeaders{d.Values, s.cfg.HTTP},
			// The headers would go along to wherever it points.
			CheckRedirect: func(r *http.Request, _ []*http.Request) error {
				return fmt.Errorf("the address moved to %s: use that one", r.URL)
			},
		}}
	}
	defer func() {
		if err == nil {
			return
		}
		if limited.Err() != nil && ctx.Err() == nil {
			err = fmt.Errorf("no answer in %v", s.cfg.CheckLimit)
		}
		if text := strings.TrimSpace(said()); text != "" {
			err = fmt.Errorf("%w\n%s", err, text)
		}
	}()
	session, err := mcp.NewClient(&mcp.Implementation{Name: ours, Version: "1"}, nil).Connect(limited, transport, nil)
	if err != nil {
		return nil, err
	}
	defer session.Close()
	for t, err := range session.Tools(limited, nil) {
		if err != nil {
			return nil, err
		}
		if slices.ContainsFunc(tools, func(have Tool) bool { return have.Name == t.Name }) {
			return nil, fmt.Errorf("it offers two tools named %s, which dsh refuses", t.Name)
		}
		tools = append(tools, Tool{Name: t.Name, Description: t.Description, ReadOnly: t.Annotations != nil && t.Annotations.ReadOnlyHint})
	}
	slices.SortFunc(tools, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return tools, nil
}

// scrubbed are the variables dsh takes out before it starts a server.
var scrubbed = regexp.MustCompile(`(?i)KEY|PASSWORD|SECRET|TOKEN|^DSH_`)

func (s *Store) command(d Definition, dir string) (*exec.Cmd, error) {
	var env []string
	path := ""
	for _, kv := range s.cfg.Env {
		name, value, _ := strings.Cut(kv, "=")
		if scrubbed.MatchString(name) {
			continue
		}
		if name == "PATH" {
			path = value
		}
		env = append(env, kv)
	}
	for _, v := range d.Values {
		if v.Name == "PATH" {
			path = v.Value
		}
		env = append(env, v.Name+"="+v.Value)
	}
	program, err := find(d.Command, path)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(program, inDir(d.Args, dir)...)
	cmd.Env, cmd.Dir = env, dir
	return cmd, nil
}

// find looks a program up on the PATH the server will have, not on ours.
func find(name, path string) (string, error) {
	if strings.Contains(name, "/") {
		return exec.LookPath(name)
	}
	for dir := range strings.SplitSeq(path, ":") {
		if !filepath.IsAbs(dir) {
			continue
		}
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s: %w", name, errors.New("no such program on the PATH"))
}

func inDir(args []string, dir string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = strings.ReplaceAll(a, Dir, dir)
	}
	return out
}

type withHeaders struct {
	values []Value
	next   http.RoundTripper
}

func (h withHeaders) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	for _, v := range h.values {
		r.Header.Set(v.Name, v.Value)
	}
	return h.next.RoundTrip(r)
}

// tail keeps the end of what a program writes to its standard error.
type tail struct {
	mu  sync.Mutex
	buf []byte
}

func (t *tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if extra := len(t.buf) - 4096; extra > 0 {
		t.buf = t.buf[extra:]
	}
	return len(p), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
