package enginetest

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/engine"
)

var credential = regexp.MustCompile(`\$\{credential:([^}]*)\}`)

// checkExtras fails the test over a setup that dsh would not take, or that
// gives a secret away. mu is held.
func (h *Harness) checkExtras(s engine.Setup) {
	secrets := map[string]string{}
	for _, kv := range s.Secrets {
		name, value, _ := strings.Cut(kv, "=")
		secrets[name] = value
	}
	for _, p := range s.Presets {
		if p.SkillDir != "" {
			if info, err := os.Stat(p.SkillDir); err != nil || !info.IsDir() || !filepath.IsAbs(p.SkillDir) {
				h.t.Errorf("dsh: no folder of skills for %s: %v", p.Name, err)
			}
			for _, f := range append(slices.Clone(s.Folders), p.Dir) {
				if within(p.SkillDir, f) {
					h.t.Errorf("dsh: %s can rewrite its skills", p.Name)
				}
			}
		}
		raw, err := json.Marshal(p)
		if err != nil {
			h.t.Error(err)
		}
		for name, value := range secrets {
			if value != "" && strings.Contains(string(raw), value) {
				h.t.Errorf("dsh: %s itself is in the setup of %s", name, p.Name)
			}
		}
		rows, err := json.Marshal(p.Connectors)
		if err != nil {
			h.t.Error(err)
		}
		for _, m := range credential.FindAllStringSubmatch(string(rows), -1) {
			if _, ok := secrets[m[1]]; !ok {
				h.t.Errorf("dsh: a connector of %s needs %s, which is not among the secrets", p.Name, m[1])
			}
		}
		for _, c := range p.Connectors {
			if ms := c.Config.StartupTimeoutMs; ms <= 0 || ms > 15_000 {
				h.t.Errorf("dsh: %s may hold every whale up for %d ms", c.Config.ServerName, ms)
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
	if p.SkillDir == "" {
		return names
	}
	files, err := filepath.Glob(filepath.Join(p.SkillDir, "*", "SKILL.md"))
	if err != nil {
		h.t.Error(err)
	}
	for _, f := range files {
		text, err := os.ReadFile(f)
		if err != nil {
			h.t.Error(err)
			continue
		}
		name := filepath.Base(filepath.Dir(f))
		head, _, closed := strings.Cut(strings.TrimPrefix(string(text), "---\n"), "\n---")
		if !strings.HasPrefix(string(text), "---\n") || !closed || !strings.Contains(head, "name:") || !strings.Contains(head, "description:") ||
			slices.Contains(h.Faults.SkillsDrop, name) {
			continue
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}
