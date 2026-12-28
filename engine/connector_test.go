package engine_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/whale"
)

func ledger(url string, values ...engine.ConnectorValue) engine.ConnectorDefinition {
	return engine.ConnectorDefinition{Name: "ledger", Title: "账本", Transport: "http", URL: url, Values: values}
}

func connect(w *enginetest.World, d engine.ConnectorDefinition, everyone bool) engine.Connector {
	w.T.Helper()
	c, err := w.AddConnector(ctx, engine.NewConnector{Definition: d, Everyone: everyone})
	w.Must(err)
	w.Sleep(3 * time.Second)
	return c
}

// plug gives how a whale stands to a connector.
func plug(w *enginetest.World, whaleID int64, name string) engine.WhaleConnector {
	w.T.Helper()
	all, err := w.WhaleConnectors(ctx, whaleID)
	w.Must(err)
	for _, x := range all {
		if x.Connector.Name == name {
			return x
		}
	}
	w.T.Fatalf("no connector %s", name)
	return engine.WhaleConnector{}
}

func wantPlug(t *testing.T, what string, x engine.WhaleConnector, state engine.ConnectorState, tools ...string) {
	t.Helper()
	if x.State != state || !slices.Equal(x.Tools, tools) {
		t.Errorf("%s: %s with %q (%s), want %s with %q", what, x.State, x.Tools, x.Reason, state, tools)
	}
}

// rowsOf gives the connectors dsh was last set up with for a whale, without the
// browser, which is on from the start.
func rowsOf(w *enginetest.World, whaleID int64) []string {
	w.T.Helper()
	starts := w.Dsh.Starts()
	var out []string
	for _, p := range starts[len(starts)-1].Presets {
		if p.Name == fmt.Sprintf("whale-%d", whaleID) {
			for _, r := range p.Connectors {
				if r.Config.ServerName != "browser" {
					out = append(out, r.Config.ServerName)
				}
			}
		}
	}
	return out
}

// It must never happen that a connector counts as usable before dsh has it.
func TestAConnectorIsReadyOnlyOnceDshHasIt(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		c := connect(w, ledger(w.Servers.Up("ledger", "", "read", "write")), false)
		if c, err := w.Connector(ctx, c.ID); err != nil || !c.Ready() || len(c.Tools) != 2 {
			t.Errorf("it was not tried by itself: %+v, %v", c, err)
		}
		wantPlug(t, "off", plug(w, id, "ledger"), engine.ConnectorOff)
		w.Must(w.SetConnectorForWhale(ctx, c.ID, id, true))
		w.Sleep(3 * time.Second)
		wantPlug(t, "before the first message", plug(w, id, "ledger"), engine.ConnectorWaiting)
		w.Events()
		w.Say(id, "在吗")
		wantPlug(t, "dsh said so", plug(w, id, "ledger"), engine.ConnectorReady, "read", "write")
		if !slices.ContainsFunc(w.Events(), func(e engine.Event) bool { return e.Kind == engine.ConnectorsChanged && e.WhaleID == id }) {
			t.Error("no event")
		}
		wantPlug(t, "the other whale", plug(w, other, "ledger"), engine.ConnectorOff)
		if rows := rowsOf(w, other); len(rows) != 0 {
			t.Errorf("the other whale has %q", rows)
		}

		// A whale at work keeps what it has, and that is what shows.
		w.Dsh.Play(other, func(t *enginetest.Turn) { t.Pause(time.Minute); t.Say("好") })
		w.Say(other, "忙一会")
		w.Must(w.SetConnectorTool(ctx, c.ID, "write", engine.ToolOff))
		wantPlug(t, "a tool switched off, dsh not told yet", plug(w, id, "ledger"), engine.ConnectorWaiting, "read", "write")
		w.Sleep(2 * time.Minute)
		w.Say(id, "在吗")
		wantPlug(t, "without the tool", plug(w, id, "ledger"), engine.ConnectorReady, "read")
		w.Must(w.SetConnectorTool(ctx, c.ID, "read", engine.ToolOff))
		w.Sleep(3 * time.Second)
		wantPlug(t, "all tools off", plug(w, id, "ledger"), engine.ConnectorEmpty)
		w.Must(w.DeleteConnector(ctx, c.ID))
		w.Sleep(3 * time.Second)
		if rows := rowsOf(w, id); len(rows) != 0 {
			t.Errorf("after it was deleted: %q", rows)
		}
	})
}

// A server that is away costs the whales its tools and nothing else.
func TestAConnectorThatIsDownIsLeftOutAndNamed(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		c := connect(w, ledger("https://ledger.test/mcp"), true)
		x := plug(w, id, "ledger")
		wantPlug(t, "nobody there", x, engine.ConnectorLeftOut)
		if x.Reason == "" || ill(w, id, engine.ConnectorMissing) != "ledger" || len(rowsOf(w, id)) != 0 {
			t.Errorf("reason %q, health %q, dsh has %q", x.Reason, ill(w, id, engine.ConnectorMissing), rowsOf(w, id))
		}
		w.Say(id, "在吗")
		state(t, w, id, engine.Done)

		w.Servers.Up("ledger", "", "read")
		w.Must(w.TryAgain(ctx, engine.ConnectorMissing))
		w.Sleep(3 * time.Second)
		w.Say(id, "在吗")
		wantPlug(t, "it is back", plug(w, id, "ledger"), engine.ConnectorReady, "read")
		if got := ill(w, id, engine.ConnectorMissing); got != "" {
			t.Errorf("health still says %q", got)
		}

		// It is lost while dsh runs. dsh does not say why, so it is tried.
		w.Servers.Down("ledger")
		w.Dsh.CutConnector("ledger")
		starts := len(w.Dsh.Starts())
		w.Say(id, "还在吗")
		w.Sleep(3 * time.Second)
		x = plug(w, id, "ledger")
		wantPlug(t, "lost", x, engine.ConnectorMissed)
		if x.Reason == "" || len(x.Missing) != 1 || ill(w, id, engine.ConnectorMissing) != "ledger" {
			t.Errorf("lost: %+v, health %q", x, ill(w, id, engine.ConnectorMissing))
		}
		if n := len(w.Dsh.Starts()); n != starts {
			t.Error("dsh was started again by itself")
		}
		w.Servers.Up("ledger", "", "read")
		w.Dsh.RestoreConnector("ledger")
		_, err := w.TryConnector(ctx, c.ID)
		w.Must(err)
		w.Sleep(3 * time.Second)
		w.Say(id, "现在呢")
		wantPlug(t, "tried by the user", plug(w, id, "ledger"), engine.ConnectorReady, "read")
	})
}

func TestAConnectorThatIsThereInPart(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		connect(w, ledger(w.Servers.Up("ledger", "", "read", "write")), true)
		w.Dsh.CutConnector("ledger", "mcp__ledger__write")
		w.Say(id, "在吗")
		x := plug(w, id, "ledger")
		wantPlug(t, "one tool gone", x, engine.ConnectorPartly, "read")
		if !slices.Equal(x.Missing, []string{"write"}) || ill(w, id, engine.ConnectorMissing) != "ledger" {
			t.Errorf("missing %q, health %q", x.Missing, ill(w, id, engine.ConnectorMissing))
		}
	})
}

// It must never happen that a key is written anywhere but to the keychain.
func TestAKeyIsNowhereInPlain(t *testing.T) {
	const key = "sk-very-secret-7f3a"
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		url := w.Servers.Up("ledger", key, "read")
		c := connect(w, ledger(url, engine.ConnectorValue{Name: "Authorization", Value: key, Secret: true}), true)
		w.Must(w.SetConnectorTool(ctx, c.ID, "read", engine.ToolDirect))
		w.Say(id, "在吗")
		wantPlug(t, "with the key", plug(w, id, "ledger"), engine.ConnectorReady, "read")
		if got := w.Keys.All(); !slices.Equal(got, []string{key}) {
			t.Errorf("the keychain has %q", got)
		}
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Theirs("ledger", "read", "{}") })
		w.Say(id, "看看账本")
		if got := w.Servers.Calls(); len(got) != 1 {
			t.Errorf("called %q", got)
		}
		// A server that says the key in its answer is no way out either.
		w.Servers.Up("ledger", "another", "read")
		wrong, err := w.TryConnector(ctx, c.ID)
		w.Must(err)
		if wrong.Problem == "" {
			t.Error("a wrong key passed")
		}
		views, err := w.WhaleConnectors(ctx, id)
		w.Must(err)
		said := map[string]any{"events": w.Events(), "log": w.Logged(), "views": views, "tried": wrong, "health": w.Health(), "setups": w.Dsh.Starts()}
		for what, v := range said {
			if raw, err := json.Marshal(v); err != nil || strings.Contains(string(raw), key) {
				t.Errorf("the key is in the %s (%v)", what, err)
			}
		}
		_, err = w.DB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`)
		w.Must(err)
		err = filepath.WalkDir(w.Dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			raw, err := os.ReadFile(p)
			if strings.Contains(string(raw), key) {
				t.Errorf("the key is in %s", p)
			}
			return err
		})
		w.Must(err)
		w.Must(w.DeleteConnector(ctx, c.ID))
		if got := w.Keys.All(); len(got) != 0 {
			t.Errorf("left in the keychain: %q", got)
		}
	})
}

func TestAKeychainThatIsLockedLeavesTheConnectorOut(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		connect(w, ledger(w.Servers.Up("ledger", "key-of-the-ledger", "read"), engine.ConnectorValue{Name: "Authorization", Value: "key-of-the-ledger", Secret: true}), true)
		w.Keys.Lock(true)
		w.Restart()
		x := plug(w, id, "ledger")
		wantPlug(t, "locked", x, engine.ConnectorLeftOut)
		if x.Reason == "" || ill(w, id, engine.ConnectorMissing) != "ledger" {
			t.Errorf("reason %q, health %q", x.Reason, ill(w, id, engine.ConnectorMissing))
		}
		w.Say(id, "在吗")
		w.Keys.Lock(false)
		w.Must(w.TryAgain(ctx, engine.ConnectorMissing))
		w.Sleep(3 * time.Second)
		w.Say(id, "在吗")
		wantPlug(t, "open", plug(w, id, "ledger"), engine.ConnectorReady, "read")
	})
}

// The browser is on from the start, the first message has it already, and no window
// is up for that. A switch the user has turned is left alone.
func TestTheBrowserIsOnFromTheStart(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		if n := len(w.Dsh.Starts()); n != 1 {
			t.Errorf("dsh was started %d times before anybody said a word", n)
		}
		id := w.NewWhale("小蓝", "")
		var got string
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			got, _ = t.Ours("connector_offer", map[string]any{"which": "browser"})
			t.Say("能")
		})
		w.Say(id, "你能操作浏览器么")
		all, err := w.Connectors(ctx)
		w.Must(err)
		if len(all) != 1 || all[0].Builtin != "browser" || all[0].Off || !all[0].Everyone || !all[0].Ready() {
			t.Fatalf("connectors: %+v", all)
		}
		if x := plug(w, id, all[0].Name); x.State != engine.ConnectorReady || !strings.Contains(got, "on already") || len(notices(t, w, id, engine.NoticeConnect)) != 0 {
			t.Errorf("with the first message it is %s, and the whale reads %q", x.State, got)
		}
		later := w.NewWhale("小黑", "")
		w.Say(later, "在吗")
		wantPlug(t, "one that came later", plug(w, later, all[0].Name), engine.ConnectorReady, plug(w, id, all[0].Name).Tools...)

		_, err = w.SetBrowser(ctx, false)
		w.Must(err)
		w.Sleep(3 * time.Second)
		w.Restart()
		w.Sleep(3 * time.Second)
		wantPlug(t, "switched off, and the app opened again", plug(w, id, all[0].Name), engine.ConnectorOff)

		// Up to 0.1.2 nothing was on record of a browser nobody had switched on.
		w.Must(w.DeleteConnector(ctx, all[0].ID))
		w.Restart()
		w.Sleep(3 * time.Second)
		if all, err = w.Connectors(ctx); err != nil || len(all) != 1 || all[0].Off || !all[0].Everyone {
			t.Errorf("never touched before the update: %+v, %v", all, err)
		}
	})
}

// Nobody chose the browser, so nobody is warned that it lacks Chrome. It is told where
// it matters: on its page, and by the whale that needs it. Once Chrome is there, the
// next start finds it.
func TestWithoutChromeTheBrowserThatIsOnBothersNobody(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.Browser.Miss(errors.New(connector.NoChrome))
		w.Restart()
		w.Must(errOf(w.TryConnector(ctx, theBrowser(w).ID)))
		id := w.NewWhale("小蓝", "")
		var got string
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			got, _ = t.Ours("connector_offer", map[string]any{"which": "browser"})
			t.Say("没有 Chrome")
		})
		w.Say(id, "你能操作浏览器么")
		if x := plug(w, id, "browser"); x.State != engine.ConnectorLeftOut || x.Reason != engine.NoChrome || !strings.Contains(got, "neither Google Chrome nor Microsoft Edge") {
			t.Errorf("it is %s for %q, and the whale reads %q", x.State, x.Reason, got)
		}
		if got := ill(w, id, engine.ConnectorMissing); got != "" {
			t.Errorf("health says %q", got)
		}
		w.Browser.Miss(nil)
		w.Restart()
		w.Say(id, "装好了")
		if x := plug(w, id, "browser"); x.State != engine.ConnectorReady {
			t.Errorf("with Chrome it is %s, %s", x.State, x.Reason)
		}
	})
}

// A Playwright that hangs does not keep whales from talking.
func TestABrowserThatHangsHoldsNobodyUp(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.DeleteConnector(ctx, theBrowser(w).ID))
		w.Browser.Hang(true)
		defer w.Browser.Hang(false)
		w.Restart()
		w.Say(id, "在吗")
		w.Sleep(5 * time.Second)
		contains(t, "conversation", chat(w, id), "whale done: ok")
	})
}

func theBrowser(w *enginetest.World) engine.Connector {
	w.T.Helper()
	all, err := w.Connectors(ctx)
	w.Must(err)
	i := slices.IndexFunc(all, func(c engine.Connector) bool { return c.Builtin == "browser" })
	if i < 0 {
		w.T.Fatalf("no browser: %+v", all)
	}
	return all[i]
}

func errOf[T any](_ T, err error) error { return err }

// It is switched once, for whales yet to come too. One that is left out stays so.
func TestTheBrowserIsForAllWhales(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.Browser.Miss(errors.New(connector.NoChrome))
		c, err := w.TryConnector(ctx, theBrowser(w).ID)
		w.Must(err)
		w.Sleep(3 * time.Second)
		x := plug(w, id, c.Name)
		wantPlug(t, "no Chrome on this computer", x, engine.ConnectorLeftOut)
		if x.Reason != engine.NoChrome {
			t.Errorf("reason %q", x.Reason)
		}
		w.Must(w.SetConnectorForWhale(ctx, c.ID, other, false))
		later := w.NewWhale("小黑", "")
		w.Sleep(3 * time.Second)
		wantPlug(t, "left out", plug(w, other, c.Name), engine.ConnectorOff)
		wantPlug(t, "one that came later", plug(w, later, c.Name), engine.ConnectorLeftOut)
		_, err = w.SetBrowser(ctx, false)
		w.Must(err)
		w.Sleep(3 * time.Second)
		for _, id := range []int64{id, other, later} {
			wantPlug(t, "closed", plug(w, id, c.Name), engine.ConnectorOff)
		}
		if got := ill(w, id, engine.ConnectorMissing); got != "" {
			t.Errorf("health still says %q", got)
		}
		again, err := w.SetBrowser(ctx, true)
		w.Must(err)
		if all, err := w.Connectors(ctx); err != nil || len(all) != 1 || again.ID != c.ID {
			t.Errorf("a second browser: %+v, %v", all, err)
		}
		w.Sleep(3 * time.Second)
		wantPlug(t, "still left out", plug(w, other, c.Name), engine.ConnectorOff)
	})
}

// Who may use it is apart from whether it is on: with nobody named it stays on, and
// the names are there again after off and on.
func TestTheBrowserIsForWhalesByName(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		c, err := w.SetBrowser(ctx, true)
		w.Must(err)
		w.Must(w.SetConnectorForEveryone(ctx, c.ID, false))
		w.Sleep(3 * time.Second)
		wantPlug(t, "nobody named yet", plug(w, id, c.Name), engine.ConnectorOff)
		if all, err := w.Connectors(ctx); err != nil || all[0].Off {
			t.Errorf("nobody named yet: %+v, %v", all, err)
		}
		w.Must(w.SetConnectorForWhale(ctx, c.ID, id, true))
		w.Sleep(3 * time.Second)
		if s := plug(w, id, c.Name).State; s == engine.ConnectorOff {
			t.Fatal("it does not have it alone")
		}
		_, err = w.SetBrowser(ctx, false)
		w.Must(err)
		w.Sleep(3 * time.Second)
		wantPlug(t, "switched off", plug(w, id, c.Name), engine.ConnectorOff)
		_, err = w.SetBrowser(ctx, true)
		w.Must(err)
		other := w.NewWhale("阿白", "")
		w.Sleep(3 * time.Second)
		wantPlug(t, "on again, not named", plug(w, other, c.Name), engine.ConnectorOff)
		if s := plug(w, id, c.Name).State; s == engine.ConnectorOff {
			t.Error("on again, the one named does not have it")
		}
	})
}

// A browser stays signed in, so what it keeps goes when the whale does. Where
// the whale worked stays.
func TestWhatAConnectorKeptGoesWithTheWhale(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		other, id := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		path := func(kind string, id int64) string { return filepath.Join(w.Dir, kind, fmt.Sprint(id)) }
		for _, id := range []int64{id, other} {
			w.Must(os.MkdirAll(filepath.Join(path("connectors", id), "browser"), 0o700))
		}
		w.Must(w.DeleteWhale(ctx, id))
		w.Sleep(5 * time.Second)
		for p, want := range map[string]bool{
			path("connectors", id): false, path("skills", id): false, path("whales", id): true,
			path("connectors", other): true, path("skills", other): true,
		} {
			if _, err := os.Stat(p); (err == nil) != want {
				t.Errorf("%s: %v, want it there: %t", p, err, want)
			}
		}
	})
}

// A whale that had a switch of its own can go with everyone again, now and
// whenever that changes.
func TestAConnectorGoesWithEveryoneAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		c := connect(w, ledger(w.Servers.Up("ledger", "", "read", "write")), true)
		is := func(when string, state engine.ConnectorState, own bool, rows int) {
			t.Helper()
			w.Sleep(3 * time.Second)
			w.Say(id, "在吗")
			if x := plug(w, id, "ledger"); x.State != state || x.Own != own {
				t.Errorf("%s: %s, own %v", when, x.State, x.Own)
			}
			if got := rowsOf(w, id); len(got) != rows {
				t.Errorf("%s: dsh has %q", when, got)
			}
		}
		is("for everyone", engine.ConnectorReady, false, 1)
		w.Must(w.SetConnectorForWhale(ctx, c.ID, id, false))
		is("switched off for one", engine.ConnectorOff, true, 0)
		w.Must(w.ConnectorFollowsEveryone(ctx, c.ID, id))
		is("with everyone again", engine.ConnectorReady, false, 1)
		w.Must(w.SetConnectorForEveryone(ctx, c.ID, false))
		is("nobody has it", engine.ConnectorOff, false, 0)
		if err := w.ConnectorFollowsEveryone(ctx, 99, id); !errors.Is(err, connector.ErrNotFound) {
			t.Errorf("no such connector: %v", err)
		}
		if err := w.ConnectorFollowsEveryone(ctx, c.ID, 99); !errors.Is(err, whale.ErrWhaleNotFound) {
			t.Errorf("no such whale: %v", err)
		}
	})
}
