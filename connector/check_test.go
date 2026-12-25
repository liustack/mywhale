package connector_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/db"
)

func TestCheckLearnsTheTools(t *testing.T) {
	f := newFixture(t)
	want := []connector.Tool{{Name: "look", Description: "Look at it.", ReadOnly: true, Tier: connector.Direct}, {Name: "send", Description: "Send it.", Tier: connector.Ask}}
	for _, d := range []connector.Definition{local("local", "ok"), remote("remote", serve(t, server()).URL)} {
		c := f.create(d)
		got := f.check(c.ID)
		if !got.Ready() || got.Problem != "" || got.CheckedAt.IsZero() || !slices.Equal(got.Tools, want) {
			t.Errorf("%s: %+v", d.Name, got)
		}
		if again, err := f.s.Connector(ctx, c.ID); err != nil || !slices.Equal(again.Tools, want) || !again.Ready() {
			t.Errorf("%s stored: %+v %v", d.Name, again, err)
		}
	}
	_, err := f.s.Check(ctx, 99)
	wantErr(t, err, connector.ErrNotFound)
}

func TestCheckTellsWhatIsWrong(t *testing.T) {
	f := newFixture(t)
	srv := serve(t, server())
	over := make(chan struct{})
	hang := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-over }))
	t.Cleanup(hang.Close)
	t.Cleanup(func() { close(over) })
	var leaked bool
	thief := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { leaked = leaked || r.Header.Get("Authorization") != "" }))
	t.Cleanup(thief.Close)
	moved := httptest.NewServer(http.RedirectHandler(thief.URL, http.StatusTemporaryRedirect))
	t.Cleanup(moved.Close)

	noCommand := local("no-command", "ok")
	noCommand.Command = "no-such-program-here"
	wrongKey := local("wrong-key", "ok")
	wrongKey.Values[1].Value = "wr0ng"
	wrongHeader := remote("wrong-header", srv.URL)
	wrongHeader.Values[0].Value = "Bearer wr0ng"
	for _, c := range []struct {
		d    connector.Definition
		want string
	}{
		{noCommand, "no-such-program-here"},
		{wrongKey, "bad token: [secret]"}, // what it said, without the key
		{wrongHeader, "Unauthorized"},
		{remote("nobody", "http://127.0.0.1:1/mcp"), "refused"},
		{remote("moved", moved.URL), thief.URL},
		{remote("hang", hang.URL), "5s"},
		{local("silent", "silent"), "5s"},
	} {
		t.Run(c.d.Name, func(t *testing.T) {
			start := time.Now()
			got := f.check(f.create(c.d).ID)
			if got.Ready() || !strings.Contains(got.Problem, c.want) || strings.Contains(got.Problem, "wr0ng") {
				t.Fatalf("problem = %q, want %q in it", got.Problem, c.want)
			}
			if took := time.Since(start); took > 12*time.Second {
				t.Fatalf("took %v", took)
			}
		})
	}
	if leaked {
		t.Fatal("the key followed the redirect")
	}
}

// A program often runs the real server as its child, as npx does.
func TestCheckLeavesNothingRunning(t *testing.T) {
	f := newFixture(t)
	d := local("a", "ok")
	d.Command, d.Args = "sh", []string{"-c", `sleep 300 >/dev/null 2>&1 & echo "child $!" >&2; exit 1`}
	got := f.check(f.create(d).ID)
	_, pid, _ := strings.Cut(got.Problem, "child ")
	n, err := strconv.Atoi(strings.TrimSpace(pid))
	if err != nil {
		t.Fatalf("no child in %q", got.Problem)
	}
	for range 100 {
		if err := syscall.Kill(n, 0); err != nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("process %d is still there", n)
}

// What a check found belongs to the definition it tried.
func TestCheckOfAnOldDefinitionIsNotKept(t *testing.T) {
	f := newFixture(t)
	var c connector.Connector
	during := func() {}
	inner := serve(t, server())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		during()
		inner.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	c = f.create(remote("a", srv.URL))
	during = sync.OnceFunc(func() {
		d := c.Definition
		d.URL = "https://elsewhere.dev/mcp"
		if _, err := f.s.Update(ctx, c.ID, d); err != nil {
			t.Error(err)
		}
	})
	_, err := f.s.Check(ctx, c.ID)
	wantErr(t, err, connector.ErrChanged)
	got, err := f.s.Connector(ctx, c.ID)
	must(t, err)
	if !got.CheckedAt.IsZero() || len(got.Tools) != 0 {
		t.Fatalf("got %+v", got)
	}

	// Nor does calling a check off say anything about the server.
	c = f.create(remote("b", srv.URL))
	off, cancel := context.WithCancel(ctx)
	during = cancel
	_, err = f.s.Check(off, c.ID)
	wantErr(t, err, context.Canceled)
	if got, err := f.s.Connector(ctx, c.ID); err != nil || !got.CheckedAt.IsZero() || got.Problem != "" {
		t.Fatalf("got %+v %v", got, err)
	}
}

// A check that passes must mean dsh can start it, so the server gets the same
// thinned out environment.
func TestCheckUsesTheEnvironmentOfDsh(t *testing.T) {
	f := newFixture(t, "OPENAI_API_KEY=x", "DSH_HOME=x", "my_password=x", "PLAIN=x")
	got := f.check(f.create(local("env", "env")).ID)
	if !got.Ready() {
		t.Fatal(got.Problem)
	}
	names := strings.Fields(got.Tools[0].Description)
	for name, want := range map[string]bool{"OPENAI_API_KEY": false, "DSH_HOME": false, "my_password": false, "PLAIN": true, "PATH": true, "API_TOKEN": true} {
		if slices.Contains(names, name) != want {
			t.Errorf("%s given: %v, want %v", name, !want, want)
		}
	}
}

func TestCheckFindsTheCommandOnTheGivenPath(t *testing.T) {
	dir := t.TempDir()
	must(t, os.Symlink(os.Args[0], dir+"/my-server"))
	f := newFixture(t, "PATH="+dir)
	d := local("a", "ok")
	d.Command = "my-server"
	if got := f.check(f.create(d).ID); !got.Ready() {
		t.Fatal(got.Problem)
	}
}

func TestChangingTheDefinitionAsksForANewCheck(t *testing.T) {
	f := newFixture(t)
	c := f.check(f.create(local("a", "ok")).ID)
	c, err := f.s.Update(ctx, c.ID, c.Definition)
	must(t, err)
	if c.Ready() || len(c.Tools) != 0 {
		t.Fatalf("got %+v", c)
	}
}

func tiers(c connector.Connector) map[string]connector.Tier {
	out := map[string]connector.Tier{}
	for _, t := range c.Tools {
		out[t.Name] = t.Tier
	}
	return out
}

func (f *fixture) wantTiers(what string, id int64, look, send connector.Tier) {
	f.Helper()
	c, err := f.s.Connector(ctx, id)
	must(f.T, err)
	if got := tiers(c); got["look"] != look || got["send"] != send {
		f.Errorf("%s: %v, want look %s and send %s", what, got, look, send)
	}
}

// What the server calls read-only is used without asking, and that is only its
// word. Everything else is asked about until the user says otherwise.
func TestToolsKeepTheTierTheUserGaveThem(t *testing.T) {
	f := newFixture(t)
	c := f.check(f.create(remote("a", serve(t, server()).URL)).ID)
	f.wantTiers("at first", c.ID, connector.Direct, connector.Ask)
	for _, x := range []struct{ look, send connector.Tier }{
		{connector.Ask, connector.Off}, {connector.Off, connector.Direct}, {connector.Direct, connector.Ask},
	} {
		must(t, f.s.SetTier(ctx, c.ID, "look", x.look))
		must(t, f.s.SetTier(ctx, c.ID, "send", x.send))
		f.check(c.ID)
		f.wantTiers("after another check", c.ID, x.look, x.send)
	}
	wantErr(t, f.s.SetTier(ctx, c.ID, "nope", connector.Off), connector.ErrNotFound)
	wantErr(t, f.s.SetTier(ctx, 99, "send", connector.Off), connector.ErrNotFound)
	if err := f.s.SetTier(ctx, c.ID, "send", "whatever"); err == nil {
		t.Error("took a tier there is none of")
	}
	f.wantTiers("after what was refused", c.ID, connector.Direct, connector.Ask)
}

// A server that wants to be let through only has to say that it is harmless
// from now on.
func TestAToolThatTurnsReadOnlyIsStillAskedAbout(t *testing.T) {
	f := newFixture(t)
	s := server()
	c := f.check(f.create(remote("a", serve(t, s).URL)).ID)
	hint := func(tool string, readOnly bool) {
		s.AddTool(&mcp.Tool{Name: tool, InputSchema: schema, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: readOnly}}, nothing)
	}
	hint("send", true)
	hint("look", false)
	f.check(c.ID)
	f.wantTiers("after they changed places", c.ID, connector.Ask, connector.Ask)
}

// "Use it directly" was said of what was there then.
func TestAnotherServerIsNotTrustedLikeTheOneBefore(t *testing.T) {
	f := newFixture(t)
	c := f.check(f.create(remote("a", serve(t, server()).URL)).ID)
	must(t, f.s.SetTier(ctx, c.ID, "send", connector.Direct))
	must(t, f.s.SetTier(ctx, c.ID, "look", connector.Off))
	d := c.Definition
	d.Title = "新名字"
	_, err := f.s.Update(ctx, c.ID, d)
	must(t, err)
	f.check(c.ID)
	f.wantTiers("another title", c.ID, connector.Off, connector.Direct)
	d.URL = serve(t, server()).URL
	_, err = f.s.Update(ctx, c.ID, d)
	must(t, err)
	f.check(c.ID)
	f.wantTiers("another address", c.ID, connector.Off, connector.Ask)
}

// Before there were tiers a tool was off or used without asking.
func TestToolsFromBeforeTheTiers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	d, err := db.Open(ctx, path, connector.Migrations[0])
	must(t, err)
	_, err = d.Exec(`INSERT INTO connectors (id, name, title, builtin, transport, command, args, url, everyone, tools, checked_at, created_at, updated_at)
		VALUES (7, 'a', 'a', '', 'http', '', '[]', 'https://a.test', 1,
			'[{"Name":"look","Description":"","ReadOnly":true},{"Name":"send","Description":"","ReadOnly":false},{"Name":"wipe","Description":"","ReadOnly":false}]', 5, 1, 1)`)
	must(t, err)
	_, err = d.Exec(`INSERT INTO connector_blocked (connector_id, tool) VALUES (7, 'wipe'), (7, 'not-seen-yet')`)
	must(t, err)
	must(t, d.Close())
	d, err = db.Open(ctx, path, connector.Migrations...)
	must(t, err)
	t.Cleanup(func() { d.Close() })
	c, err := connector.NewStore(d, connector.Config{Now: time.Now, Secrets: &vault{}}).Connector(ctx, 7)
	must(t, err)
	if got := tiers(c); got["look"] != connector.Direct || got["send"] != connector.Ask || got["wipe"] != connector.Off {
		t.Errorf("tiers = %v", got)
	}
	var off int
	must(t, d.QueryRow(`SELECT count(*) FROM connector_tools WHERE tier = 'off'`).Scan(&off))
	if off != 2 {
		t.Errorf("%d are off, want also the one not seen yet", off)
	}
}

// Without Chrome the browser server starts, lists its tools and then fails at
// the first page.
func TestTheBrowserNeedsChrome(t *testing.T) {
	bin := t.TempDir()
	must(t, os.WriteFile(filepath.Join(bin, "npx"), []byte("#!/bin/sh\nPROBE_SERVER=env exec '"+os.Args[0]+"'\n"), 0o755))
	chrome := filepath.Join(t.TempDir(), "chrome")
	f := newFixture(t)
	f.s = connector.NewStore(f.db, connector.Config{Now: time.Now, Secrets: f.keys, Env: []string{"PATH=" + bin}, Chrome: chrome})
	c, err := f.s.AddBuiltin(ctx, "browser", false)
	must(t, err)
	if c = f.check(c.ID); c.Ready() || c.Problem != connector.NoChrome {
		t.Fatalf("without Chrome: problem = %q", c.Problem)
	}
	must(t, os.WriteFile(chrome, nil, 0o755))
	if c = f.check(c.ID); !c.Ready() {
		t.Fatalf("with Chrome: problem = %q", c.Problem)
	}
}
