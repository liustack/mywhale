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

// Check tries the connector now: it connects the way a Relay will and asks for the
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
	if err == nil {
		tools, err = s.try(ctx, c, secrets)
	}
	problem := ""
	if err != nil {
		problem = cmp.Or(tidy(hide(err.Error(), secrets)), "unknown")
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
		// Written down, or a server could get around being asked about by
		// calling the tool read-only next time.
		for _, t := range tools {
			if t.ReadOnly {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO connector_tools (connector_id, tool, tier) VALUES (?, ?, ?)`, id, t.Name, Ask); err != nil {
				return err
			}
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
func (s *Store) try(ctx context.Context, c Connector, secrets map[string]string) (tools []Tool, err error) {
	limited, cancel := context.WithTimeout(ctx, s.cfg.CheckLimit)
	defer cancel()
	dir, err := os.MkdirTemp("", "mywhale-check-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	w, err := s.dial(limited, c, secrets, 0, dir)
	if err != nil {
		if limited.Err() != nil && ctx.Err() == nil {
			err = fmt.Errorf("no answer in %v: %w", s.cfg.CheckLimit, err)
		}
		return nil, err
	}
	defer w.hangUp()
	for t, err := range w.Tools(limited, nil) {
		if err != nil {
			if limited.Err() != nil && ctx.Err() == nil {
				err = fmt.Errorf("no answer in %v", s.cfg.CheckLimit)
			}
			return nil, w.explain(err)
		}
		if slices.ContainsFunc(tools, func(have Tool) bool { return have.Name == t.Name }) {
			return nil, fmt.Errorf("it offers two tools named %s, which dsh refuses", t.Name)
		}
		says := cmp.Or(t.Annotations, &mcp.ToolAnnotations{})
		no := func(hint *bool) bool { return hint != nil && !*hint }
		tools = append(tools, Tool{Name: t.Name, Description: t.Description, ReadOnly: says.ReadOnlyHint || c.Builtin == browserKey && slices.Contains(looks, t.Name),
			Keeps: no(says.DestructiveHint) && no(says.OpenWorldHint)})
	}
	slices.SortFunc(tools, func(a, b Tool) int { return strings.Compare(a.Name, b.Name) })
	return tools, nil
}

// Line is a way to a server that is there already.
type Line struct {
	Transport mcp.Transport
	// End ends what is behind it, Said gives what that wrote last. Both may be nil.
	End  func()
	Said func() string
}

// Program is the Line to a program that speaks over its standard input and
// output. It is ended together with everything it started.
func Program(cmd *exec.Cmd) Line {
	said := &tail{}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stderr = said
	return Line{
		Transport: &mcp.CommandTransport{Command: cmd, TerminateDuration: 5 * time.Second},
		End: func() {
			if cmd.Process != nil {
				// Servers started through npx and the like are children of children.
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		},
		Said: said.String,
	}
}

// wire is a connection to a server and what is behind it.
type wire struct {
	*mcp.ClientSession
	Line
}

// hangUp ends the connection, and the program with everything it started.
func (w *wire) hangUp() {
	if w.ClientSession != nil {
		w.Close() // it ends the program if it can
	}
	if w.End != nil {
		w.End()
	}
}

// explain adds to an error what the program said last.
func (w *wire) explain(err error) error {
	if w.Said == nil {
		return err
	}
	if text := strings.TrimSpace(w.Said()); text != "" {
		return fmt.Errorf("%w\n%s", err, text)
	}
	return err
}

// dial connects to a server for a whale, or for a check when that is 0. ctx only
// limits how long that may take. dir is the folder a program runs in and may
// use.
func (s *Store) dial(ctx context.Context, c Connector, secrets map[string]string, whaleID int64, dir string) (*wire, error) {
	l, err := s.line(ctx, c, secrets, whaleID, dir)
	if err != nil {
		return nil, err
	}
	w := &wire{Line: l}
	// Nobody here could answer a server that asks something back.
	client := mcp.NewClient(&mcp.Implementation{Name: "mywhale", Version: "1"}, &mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{}})
	if w.ClientSession, err = client.Connect(ctx, l.Transport, nil); err != nil {
		w.hangUp()
		return nil, w.explain(err)
	}
	return w, nil
}

func (s *Store) line(ctx context.Context, c Connector, secrets map[string]string, whaleID int64, dir string) (Line, error) {
	if c.Builtin == browserKey {
		if s.cfg.Browser == nil {
			return Line{}, errors.New("connector: this Store was given no Browser")
		}
		return s.cfg.Browser.Connect(ctx, whaleID, dir)
	}
	d := c.Definition
	d.Values = slices.Clone(d.Values)
	for i, v := range d.Values {
		if v.Secret {
			d.Values[i].Value = secrets[v.Name]
		}
	}
	switch d.Transport {
	case Own:
		if s.cfg.Own == nil {
			return Line{}, fmt.Errorf("there is no %s in this application", d.Name)
		}
		server, err := s.cfg.Own(d.Name, whaleID)
		if err != nil {
			return Line{}, err
		}
		here, there := mcp.NewInMemoryTransports()
		// It ends with the other end of the line.
		_, err = server.Connect(context.WithoutCancel(ctx), there, nil)
		return Line{Transport: here}, err
	case Stdio:
		cmd, err := s.command(d, dir)
		if err != nil {
			return Line{}, err
		}
		return Program(cmd), nil
	}
	return Line{Transport: &mcp.StreamableClientTransport{Endpoint: d.URL, MaxRetries: -1, DisableStandaloneSSE: true, HTTPClient: &http.Client{
		Transport: withHeaders{d.Values, s.cfg.HTTP},
		// The headers would go along to wherever it points.
		CheckRedirect: func(r *http.Request, _ []*http.Request) error {
			return fmt.Errorf("the address moved to %s: use that one", r.URL)
		},
	}}}, nil
}

// hide takes secrets out of a text.
func hide(text string, secrets map[string]string) string {
	for _, secret := range secrets {
		text = strings.ReplaceAll(text, secret, "[secret]")
	}
	return text
}

// scrubbed are variables a server has no business with.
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
