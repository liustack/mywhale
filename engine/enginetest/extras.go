package enginetest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	conn "github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

// checkExtras fails the test over a setup that dsh would not take. mu is held.
func (h *Harness) checkExtras(s engine.Setup) {
	for _, p := range s.Presets {
		if p.Look != strings.HasSuffix(p.Name, "-look") || p.Look && (p.Permission != whale.PermissionReadOnly || p.Computer) {
			h.t.Errorf("dsh: %s only looks and could do more: %+v", p.Name, p)
		}
		for _, dir := range p.SkillDirs {
			if info, err := os.Stat(dir); err != nil || !info.IsDir() || !filepath.IsAbs(dir) {
				h.t.Errorf("dsh: no folder of skills for %s: %v", p.Name, err)
			}
			if within(dir, p.Dir) {
				h.t.Errorf("dsh: %s can rewrite its skills", p.Name)
			}
		}
		for _, c := range p.Connectors {
			if ms := c.Config.StartupTimeoutMs; ms <= 0 || ms > 15_000 {
				h.t.Errorf("dsh: %s may hold every whale up for %d ms", c.Config.ServerName, ms)
			}
			if c.Config.Headers["Authorization"] != "Bearer "+p.ToolsToken || !strings.HasPrefix(c.Config.URL, tools.Root(p.ToolsURL)+"/connectors/") {
				h.t.Errorf("dsh: %s of %s does not lead to the application", c.Config.ServerName, p.Name)
			}
			if len(toolsOf(p, c.Config.ServerName)) == 0 {
				h.t.Errorf("dsh: %s has no tool of %s", p.Name, c.Config.ServerName)
			}
		}
	}
}

func toolsOf(p engine.Preset, connector string) []string {
	var out []string
	for _, t := range p.ConnectorTools {
		if strings.HasPrefix(t, "mcp__"+connector+"__") {
			out = append(out, t)
		}
	}
	return out
}

// CutConnector takes tools of a connector away, or all of them when none is
// named, as a server that does not start or is lost. A whale notices with its
// next step. RestoreConnector brings them back.
func (h *Harness) CutConnector(name string, tools ...string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.cut[name] = tools
}

func (h *Harness) RestoreConnector(name string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.cut, name)
}

// Theirs calls a tool of a connector for real, through the application, and
// gives what the model reads. When the turn is stopped the call is given up.
func (t *Turn) Theirs(connector, tool, args string) (answer string, failed bool) {
	call := t.Call("mcp__"+connector+"__"+tool, args)
	answer, failed = t.reach(connector, tool, args)
	t.finishTheirs(call, answer, failed)
	return answer, failed
}

func (t *Turn) finishTheirs(call, answer string, failed bool) {
	t.open = slices.DeleteFunc(t.open, func(id string) bool { return id == call })
	t.signal(engine.ToolEnded{CallID: call, Output: answer, Failed: failed})
}

// reach is a call to a connector that nothing is said of.
func (t *Turn) reach(connector, tool, args string) (answer string, failed bool) {
	t.unlessStopped(func(ctx context.Context) {
		answer, failed = t.h.CallConnector(ctx, t.s.preset, connector, tool, args)
	})
	return answer, failed
}

// unlessStopped makes a call that is given up when the turn is stopped, and the
// scene with it.
func (t *Turn) unlessStopped(call func(ctx context.Context)) {
	ctx, cancel := context.WithCancel(context.Background())
	over := make(chan struct{})
	go func() {
		defer close(over)
		select {
		case <-t.stop:
			cancel()
		case <-ctx.Done():
		}
	}()
	defer func() {
		cancel()
		<-over
	}()
	call(ctx)
	select {
	case <-t.stop:
		runtime.Goexit()
	default:
	}
}

// CallConnector calls a tool of a connector as a preset, outside any turn. It
// ends with dsh.
func (h *Harness) CallConnector(ctx context.Context, name, connector, tool, args string) (answer string, failed bool) {
	h.mu.Lock()
	i := slices.IndexFunc(h.setup.Presets, func(p engine.Preset) bool { return p.Name == name })
	p, died := h.setup.Presets[i], h.died
	h.mu.Unlock()
	ctx, cancel := context.WithCancel(ctx)
	over := make(chan struct{})
	go func() {
		defer close(over)
		select {
		case <-died:
			cancel()
		case <-ctx.Done():
		}
	}()
	defer func() {
		cancel()
		<-over
	}()
	i = slices.IndexFunc(p.Connectors, func(r conn.Row) bool { return r.Config.ServerName == connector })
	if i < 0 {
		h.t.Errorf("dsh: %s has no connector %s", name, connector)
		return "", true
	}
	c, err := h.dial(p.Connectors[i].Config.URL, p.ToolsToken)
	if err != nil {
		return err.Error(), true
	}
	defer c.Close()
	res, err := c.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: json.RawMessage(args)})
	if err != nil {
		return err.Error(), true
	}
	for _, part := range res.Content {
		if text, ok := part.(*mcp.TextContent); ok {
			answer += text.Text
		}
	}
	return answer, res.IsError
}

// checkConnectors tells of the connectors that are not there, the first time
// and after a change.
func (t *Turn) checkConnectors() {
	h := t.h
	h.mu.Lock()
	i := slices.IndexFunc(h.setup.Presets, func(p engine.Preset) bool { return p.Name == t.s.preset })
	if i < 0 || len(h.setup.Presets[i].Connectors) == 0 {
		h.mu.Unlock()
		return
	}
	p := h.setup.Presets[i]
	var without []engine.MissingConnector
	for _, c := range p.Connectors {
		name := c.Config.ServerName
		lost, cut := h.cut[name]
		all := toolsOf(p, name)
		missing := slices.DeleteFunc(slices.Clone(all), func(tool string) bool { return len(lost) > 0 && !slices.Contains(lost, tool) })
		if cut && len(missing) > 0 {
			without = append(without, engine.MissingConnector{Name: name, Tools: missing, Gone: len(missing) == len(all)})
		}
	}
	same := t.s.looked && slices.EqualFunc(t.s.without, without, func(a, b engine.MissingConnector) bool {
		return a.Name == b.Name && slices.Equal(a.Tools, b.Tools)
	})
	t.s.without, t.s.looked = without, true
	h.mu.Unlock()
	if !same {
		t.signal(engine.ConnectorsChecked{Missing: without})
	}
}

// Skills implements engine.Harness. Like dsh it reads the folder and says
// nothing of what it does not understand.
func (h *Harness) Skills(_ context.Context, id string) ([]string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.up {
		return nil, engine.ErrGone
	}
	s := h.open[id]
	if s == nil {
		return nil, engine.ErrNoSession
	}
	if err := h.ill(s.preset); err != nil {
		return nil, err
	}
	if h.Faults.Skills != nil {
		return nil, h.Faults.Skills
	}
	i := slices.IndexFunc(h.setup.Presets, func(p engine.Preset) bool { return p.Name == s.preset })
	now := h.found(h.setup.Presets[i])
	had := h.listed[s.preset]
	switch {
	case had == nil:
		had = &skillset{names: now}
		h.listed[s.preset] = had
	case slices.Equal(had.names, now):
		had.next = nil
	case had.next == nil || !slices.Equal(had.next, now):
		had.next, had.since = now, time.Now()
	}
	if had.next != nil && time.Since(had.since) >= h.Faults.SkillsLag {
		had.names, had.next = had.next, nil
	}
	return slices.Clone(had.names), nil
}

// found reads the skills of a whale. mu is held.
func (h *Harness) found(p engine.Preset) []string {
	names := []string{}
	if p.Computer {
		names = append(names, "computer-use") // comes with dsh
	}
	var files []string
	for _, dir := range p.SkillDirs {
		in, err := filepath.Glob(filepath.Join(dir, "*", "SKILL.md"))
		if err != nil {
			h.t.Error(err)
		}
		files = append(files, in...)
	}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			h.t.Error(err)
			continue
		}
		head, _, closed := strings.Cut(strings.TrimPrefix(string(text), "---\n"), "\n---")
		_, name, _ := strings.Cut(head, "name: ")
		name, _, _ = strings.Cut(name, "\n")
		name = strings.Trim(name, `"`)
		if !strings.HasPrefix(string(text), "---\n") || !closed || name == "" || !strings.Contains(head, "description:") || slices.Contains(h.Faults.SkillsDrop, name) {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
