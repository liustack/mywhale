package harness_test

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
	"github.com/liustack/mywhale/whale"
)

// allows gives the tools dsh lets a preset have, by the patch it was given.
func allows(t *testing.T, patch []byte, preset string) []string {
	t.Helper()
	var rows []struct {
		Insert []struct {
			ID     string
			Config json.RawMessage
		}
	}
	if err := json.Unmarshal(patch, &rows); err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		for _, in := range r.Insert {
			if in.ID != "preset-"+preset {
				continue
			}
			var c struct {
				Plugins []struct {
					ID     string
					Config json.RawMessage
				}
			}
			if err := json.Unmarshal(in.Config, &c); err != nil {
				t.Fatal(err)
			}
			for _, p := range c.Plugins {
				var list struct{ Allow []string }
				if p.ID == "tool-registry-native" {
					if err := json.Unmarshal(p.Config, &list); err != nil {
						t.Fatal(err)
					}
					return list.Allow
				}
			}
		}
	}
	t.Fatalf("dsh is given no %s", preset)
	return nil
}

// It must never happen that a whale that only looks is given a tool of dsh that
// writes a file, runs a command or controls the computer.
func TestALookHasNoToolThatChanges(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) { turn.Say("好") })
	kept := &notes{Launcher: srv}
	f := deaf(t, srv, "whale-1")
	f.h = harness.New(harness.Config{Dir: t.TempDir(), CredentialsFile: "/login.yaml", Model: "deepseek-flash", Launcher: kept})
	t.Cleanup(func() { f.h.Close(context.Background()) })
	f.ear = listen(t, f.h)
	f.start()

	look := f.setup.Presets[0]
	look.Name, look.Look, look.Permission = "whale-1-look", true, whale.PermissionReadOnly
	f.setup.Presets = append(f.setup.Presets, look)
	// It joins while the others go on, so no trial waits for anybody.
	if err := f.h.AddPreset(testContext(t), look); err != nil {
		t.Fatal(err)
	}
	wouldDo := toolname.In(toolname.Standing, tools.WouldDo)
	got := allows(t, kept.patch, look.Name)
	for _, name := range got {
		if !strings.HasPrefix(name, "mcp__"+toolname.Standing) && !slices.Contains([]string{"read", "read_image", "glob", "grep", "web_search", "web_fetch"}, name) {
			t.Errorf("it has %s", name)
		}
	}
	if !slices.Contains(got, wouldDo) || !slices.Contains(got, "read") {
		t.Errorf("it has only %v", got)
	}
	if all := allows(t, kept.patch, "whale-1"); slices.Contains(all, wouldDo) || !slices.Contains(all, "bash") {
		t.Errorf("the whale at work has %v", all)
	}
	// dsh ends the turn if it shows the whale anything else.
	id := f.session(look.Name)
	f.send(id, "message-1", engine.Queue)
	if end, _ := until[engine.TurnEnded](f.ear); end.End != engine.EndCompleted {
		t.Errorf("end = %+v", end)
	}
	if got := srv.Permission(id); got != "read-only" {
		t.Errorf("it may %s", got)
	}

	for what, change := range map[string]func(*engine.Preset){
		"write": func(p *engine.Preset) { p.Permission = whale.PermissionWorkspaceWrite },
		"click": func(p *engine.Preset) { p.Computer = true },
	} {
		p := look
		p.Name = "whale-2-look"
		if change(&p); f.h.AddPreset(testContext(t), p) == nil {
			t.Errorf("one that looks may %s", what)
		}
	}
}
