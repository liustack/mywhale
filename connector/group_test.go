package connector_test

import (
	"errors"
	"testing"

	"github.com/liustack/mywhale/connector"
)

// wantAll compares the tiers of the tools named.
func (f *fixture) wantAll(what string, id int64, want map[string]connector.Tier) {
	f.Helper()
	c, err := f.s.Connector(ctx, id)
	must(f.T, err)
	got := tiers(c)
	for name, w := range want {
		if got[name] != w {
			f.Errorf("%s: %s is %s, want %s", what, name, got[name], w)
		}
	}
}

// A group changes at once, and what the user turned off alone stays off, there
// and back. Once all of a group is off it only comes back to being asked about.
func TestAGroupOfToolsChangesTogether(t *testing.T) {
	const off, ask, direct = connector.Off, connector.Ask, connector.Direct
	f := newFixture(t)
	c := f.check(f.create(remote("a", serve(t, server("write", "wipe")).URL)).ID)
	group := func(to connector.Tier) { t.Helper(); must(t, f.s.SetTiers(ctx, c.ID, false, to)) }
	must(t, f.s.SetTier(ctx, c.ID, "wipe", off))
	want := func(what string, look, send, write, wipe connector.Tier) {
		t.Helper()
		f.wantAll(what, c.ID, map[string]connector.Tier{"look": look, "send": send, "write": write, "wipe": wipe})
	}

	group(direct)
	want("directly", direct, direct, direct, off)
	group(off)
	want("off", direct, off, off, off)
	if err := f.s.SetTiers(ctx, c.ID, false, direct); !errors.Is(err, connector.ErrAllOff) {
		t.Errorf("from off to direct in one step: %v", err)
	}
	want("after it was refused", direct, off, off, off)
	f.check(c.ID)
	group(ask)
	want("back again", direct, ask, ask, off)

	// Turned off alone after the group was: that is the user's word too.
	group(off)
	must(t, f.s.SetTier(ctx, c.ID, "write", ask))
	must(t, f.s.SetTier(ctx, c.ID, "write", off))
	group(ask)
	want("one turned off meanwhile", direct, ask, off, off)

	// Nothing to bring back: each was turned off alone.
	must(t, f.s.SetTier(ctx, c.ID, "send", off))
	if err := f.s.SetTiers(ctx, c.ID, false, ask); !errors.Is(err, connector.ErrAllOff) {
		t.Errorf("with all turned off one by one: %v", err)
	}
	want("one by one", direct, off, off, off)

	must(t, f.s.SetTiers(ctx, c.ID, true, off))
	must(t, f.s.SetTiers(ctx, c.ID, true, ask))
	want("the ones that read", ask, off, off, off)
	wantErr(t, f.s.SetTiers(ctx, 99, true, ask), connector.ErrNotFound)
	if err := f.s.SetTiers(ctx, c.ID, true, "whatever"); err == nil {
		t.Error("took a tier there is none of")
	}
}

// Running code and sending files go with no group, whatever they are set to.
func TestSomeToolsOfTheBrowserGoWithNoGroup(t *testing.T) {
	f := newFixture(t)
	c, err := f.s.AddBuiltin(ctx, "browser", false)
	must(t, err)
	_, err = f.db.Exec(`UPDATE connectors SET checked_at = 1, tools = '[{"Name":"browser_click"},{"Name":"browser_evaluate"},{"Name":"browser_file_upload"},{"Name":"browser_run_code_unsafe"},{"Name":"browser_find","ReadOnly":true}]' WHERE id = ?`, c.ID)
	must(t, err)
	must(t, f.s.SetTier(ctx, c.ID, "browser_evaluate", connector.Ask))
	for _, to := range []connector.Tier{connector.Direct, connector.Off, connector.Ask} {
		must(t, f.s.SetTiers(ctx, c.ID, false, to))
		f.wantAll(string(to), c.ID, map[string]connector.Tier{"browser_click": to, "browser_evaluate": connector.Ask,
			"browser_file_upload": connector.Off, "browser_run_code_unsafe": connector.Off, "browser_find": connector.Direct})
	}
	c, err = f.s.Connector(ctx, c.ID)
	must(t, err)
	for _, tool := range c.Tools {
		if want := tool.Name != "browser_click" && tool.Name != "browser_find"; tool.Alone != want {
			t.Errorf("%s goes alone: %v", tool.Name, tool.Alone)
		}
	}
}
