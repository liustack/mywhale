package connector_test

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/connector"
)

func TestForWhaleGivesDshItsRows(t *testing.T) {
	f := newFixture(t)
	url := serve(t, server("wo rd", strings.Repeat("long", 20))).URL
	r := remote("remote", url)
	r.Values = append(r.Values, connector.Value{Name: "X-Team", Value: "blue"})
	f.check(f.create(r).ID)
	l := local("local", "ok")
	l.Args = append(l.Args, "--data={dir}/profile", "$HOME")
	c := f.check(f.create(l).ID)
	must(t, f.s.SetTier(ctx, c.ID, "send", connector.Off))

	set := f.forWhale(blue)
	if len(set.Left) != 0 {
		t.Fatalf("left out %+v", set.Left)
	}
	b, err := json.Marshal(set.Rows)
	must(t, err)
	// The shape dsh takes. All of them lead to the Relay.
	row := func(id, name string) string {
		return `{"id":"connector-` + id + `","name":"@deepseek-ai/dsh-mcp-client","config":{` +
			`"serverName":"` + name + `","transport":"streamable-http","url":"http://127.0.0.1:7100/connectors/` + id + `/1",` +
			`"headers":{"Authorization":"Bearer t0ken"},"startupTimeoutMs":10000,"toolCallTimeoutMs":2147000000}}`
	}
	if want := "[" + row("2", "local") + "," + row("1", "remote") + "]"; string(b) != want {
		t.Fatalf("rows\n%s\nwant\n%s", b, want)
	}
	if strings.Contains(string(b), "s3cret") {
		t.Fatal("a secret is in the rows")
	}
	// The last two as dsh makes them, taken from its own function.
	if want := []string{
		"mcp__local__look", "mcp__remote__" + strings.Repeat("long", 9) + "lo_f9080789f23e", "mcp__remote__look", "mcp__remote__send", "mcp__remote__wo_rd_682993345c44",
	}; !slices.Equal(set.Tools, want) {
		t.Fatalf("tools = %v\nwant %v", set.Tools, want)
	}
}

// JavaScript counts a character outside the basic plane as two.
func TestToolNameCountsLikeDsh(t *testing.T) {
	if got := connector.ToolName("remote", "a😀"); got != "mcp__remote__a___01a66d0b9b47" {
		t.Fatal(got)
	}
}

// Its row would slow down every start of dsh for nothing.
func TestForWhaleLeavesOutAConnectorWithoutTools(t *testing.T) {
	f := newFixture(t)
	c := f.check(f.create(remote("quiet", serve(t, server()).URL)).ID)
	for _, tool := range c.Tools {
		must(t, f.s.SetTier(ctx, c.ID, tool.Name, connector.Off))
	}
	if set := f.forWhale(blue); len(set.Rows) != 0 || len(set.Tools) != 0 || len(set.Left) != 0 {
		t.Fatalf("set = %+v, want nothing", set)
	}
}

func TestForWhaleFollowsTheSwitches(t *testing.T) {
	f := newFixture(t)
	url := serve(t, server()).URL
	shared, private := f.check(f.create(remote("shared", url)).ID), f.check(f.create(remote("private", url)).ID)
	must(t, f.s.SetEveryone(ctx, private.ID, false))
	must(t, f.s.SetWhale(ctx, private.ID, blue, false))
	must(t, f.s.SetWhale(ctx, private.ID, blue, true))
	must(t, f.s.SetWhale(ctx, shared.ID, orange, false))
	of := func(w int64) []string {
		var out []string
		for _, r := range f.forWhale(w).Rows {
			out = append(out, r.Config.ServerName)
		}
		return out
	}
	if got := of(blue); !slices.Equal(got, []string{"private", "shared"}) {
		t.Fatalf("blue has %v", got)
	}
	if got := of(orange); got != nil {
		t.Fatalf("orange has %v", got)
	}
	if got, err := f.s.Switches(ctx, private.ID); err != nil || !maps.Equal(got, map[int64]bool{blue: true}) {
		t.Fatalf("switches = %v, %v", got, err)
	}
	// Without its switch the whale goes with everyone.
	must(t, f.s.ClearWhale(ctx, shared.ID, orange))
	must(t, f.s.ClearWhale(ctx, shared.ID, orange))
	if got := of(orange); !slices.Equal(got, []string{"shared"}) {
		t.Fatalf("back with everyone orange has %v", got)
	}
	must(t, f.s.SetEveryone(ctx, shared.ID, false))
	if got := of(orange); got != nil {
		t.Fatalf("everyone has it no longer, orange has %v", got)
	}
	must(t, f.s.SetEveryone(ctx, shared.ID, true))
	wantErr(t, f.s.ClearWhale(ctx, 99, orange), connector.ErrNotFound)
	must(t, f.s.SetWhale(ctx, shared.ID, orange, false))
	wantErr(t, f.s.SetEveryone(ctx, 99, true), connector.ErrNotFound)
	wantErr(t, f.s.SetWhale(ctx, 99, blue, true), connector.ErrNotFound)
	tx, err := f.db.BeginTx(ctx, nil)
	must(t, err)
	must(t, f.s.DeleteWhale(ctx, tx, orange))
	must(t, tx.Commit())
	if got := of(orange); !slices.Equal(got, []string{"shared"}) {
		t.Fatalf("after the whale is gone: %v", got)
	}
}

// What a whale should have and cannot is named, never dropped in silence.
func TestForWhaleNamesWhatItLeavesOut(t *testing.T) {
	f := newFixture(t)
	url := serve(t, server()).URL
	f.create(remote("a-unchecked", url))
	bad := remote("b-broken", url)
	bad.Values[0].Value = "x"
	f.check(f.create(bad).ID)
	set := f.forWhale(blue)
	if len(set.Rows) != 0 || len(set.Tools) != 0 || len(set.Left) != 2 ||
		set.Left[0].Name != "a-unchecked" || set.Left[1].Problem == "" {
		t.Fatalf("set = %+v", set)
	}

	f = newFixture(t)
	f.check(f.create(remote("lost-key", url)).ID)
	clear(f.keys.keys)
	set = f.forWhale(blue)
	if len(set.Rows) != 0 || len(set.Left) != 1 || !strings.Contains(set.Left[0].Problem, "Authorization") {
		t.Fatalf("set = %+v", set)
	}
}

func TestBrowser(t *testing.T) {
	f := newFixture(t)
	c, err := f.s.AddBuiltin(ctx, "browser", false)
	must(t, err)
	if c.Builtin != "browser" || c.Everyone || c.Transport != connector.Stdio || c.Ready() {
		t.Fatalf("got %+v", c)
	}
	_, err = f.s.AddBuiltin(ctx, "browser", false)
	wantErr(t, err, connector.ErrNameTaken)
	_, err = f.s.AddBuiltin(ctx, "teapot", false)
	wantErr(t, err, connector.ErrNotFound)
}

// The tools a builtin blocks are blocked at the first check already.
func TestBlockedFromTheStart(t *testing.T) {
	f := newFixture(t)
	c, err := f.s.Create(ctx, connector.New{Definition: local("a", "ok"), Everyone: true, Blocked: []string{"send"}})
	must(t, err)
	f.check(c.ID)
	if got := f.forWhale(blue).Tools; !slices.Equal(got, []string{"mcp__a__look"}) {
		t.Fatalf("tools = %v", got)
	}
}

// Only the browser is loaded when it is needed. Whoever adds a connector of their
// own wants to use it.
func TestOnlyTheBrowserIsLoadedOnDemand(t *testing.T) {
	f := newFixture(t)
	b, err := f.s.AddBuiltin(ctx, "browser", true)
	must(t, err)
	f.check(b.ID)
	f.check(f.create(local("local", "ok")).ID)
	set := f.forWhale(blue)
	if len(set.Rows) != 2 {
		t.Fatalf("rows = %+v, left out %+v", set.Rows, set.Left)
	}
	for _, r := range set.Rows {
		if want := map[string]string{"browser": "on-demand", "local": ""}[r.Config.ServerName]; r.Config.ToolLoading != want {
			t.Errorf("%s loads %q, want %q", r.Config.ServerName, r.Config.ToolLoading, want)
		}
	}
	if !slices.Contains(set.Tools, "mcp__browser__browser_navigate") || !slices.Contains(set.Tools, "mcp__browser__"+connector.HandOver) {
		t.Errorf("tools = %v", set.Tools)
	}
}
