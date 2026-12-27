package chrome

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/liustack/mywhale/connector"
)

// program writes one that answers with this version.
func program(t *testing.T, version string) string {
	t.Helper()
	at := filepath.Join(t.TempDir(), "node")
	if err := os.WriteFile(at, []byte("#!/bin/sh\necho "+version+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return at
}

func TestFindingWhatItRunsOn(t *testing.T) {
	old, good, desktop := program(t, "18.20.0"), program(t, "22.1.0"), program(t, "24.0.0")
	none := filepath.Join(t.TempDir(), "none")
	for _, c := range []struct {
		name, path      string
		programs, desks []string
		browser, node   string
		env             int
		problem         string
	}{
		{"both", filepath.Dir(old) + ":relative::" + filepath.Dir(good), []string{none, good}, []string{desktop}, good, good, 0, ""},
		{"only the desktop application has a node", filepath.Dir(old), []string{good}, []string{none, desktop}, good, desktop, 1, ""},
		{"no node", filepath.Dir(old), []string{good}, []string{none}, good, "", 0, connector.NoNode},
		{"no browser", filepath.Dir(good), []string{none}, nil, "", good, 0, connector.NoChrome},
	} {
		b := New(Config{Dir: t.TempDir(), Programs: c.programs, Desktops: append([]string{}, c.desks...), Getenv: func(name string) string { return map[string]string{"PATH": c.path}[name] }})
		_, err := b.Connect(t.Context(), 1, t.TempDir())
		if got := ""; err != nil {
			if got = err.Error(); got != c.problem {
				t.Errorf("%s: %q", c.name, got)
			}
		} else if c.problem != "" {
			t.Errorf("%s: no problem", c.name)
		}
		if at, _ := b.browser(); at != c.browser {
			t.Errorf("%s: browser %q", c.name, at)
		}
		if n, _ := b.node(t.Context()); n.program != c.node || len(n.env) != c.env {
			t.Errorf("%s: node %+v", c.name, n)
		}
	}
}

// What the user keeps in the environment is not handed on.
func TestTheEnvironmentIsNotHandedOn(t *testing.T) {
	b := New(Config{Getenv: func(name string) string { return "x" }})
	for _, kv := range b.env() {
		switch kv {
		case "HOME=x", "USER=x", "LOGNAME=x", "TMPDIR=x", "LANG=x", "PATH=x":
		default:
			t.Errorf("%s is handed on", kv)
		}
	}
}
