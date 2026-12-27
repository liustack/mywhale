package connector_test

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/connector/browsertest"
	"github.com/liustack/mywhale/db"
)

const till = "https://pay.test/frame"

// market is a page with a control of every kind there is to tell apart.
func market(t *testing.T) *surfing {
	t.Helper()
	x := surf(t)
	attrs := func(kv ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	x.b.Put(shop, browsertest.Site{Title: "Shop", Controls: []browsertest.Control{
		{Ref: "e1", Is: "link", Tag: "a", Attrs: attrs("href", "/cart"), Words: "Cart"},
		{Ref: "e2", Is: "textbox", Tag: "input", Attrs: attrs("name", "q"), Words: "Search"},
		{Ref: "e3", Is: "checkbox", Tag: "input", Attrs: attrs("type", "checkbox"), Words: "Gift"},
		{Ref: "e4", Is: "combobox", Tag: "select", Words: "Size"},
		{Ref: "e5", Is: "textbox", Tag: "textarea", Words: "Note"},
		{Ref: "e6", Is: "tab", Tag: "other", Attrs: attrs("role", "tab"), Words: "Reviews"},
		{Ref: "e10", Is: "button", Tag: "button", Words: "Order now"},
		{Ref: "e11", Is: "button", Tag: "input", Attrs: attrs("type", "SUBMIT"), Words: "Send"},
		{Ref: "e12", Is: "button", Tag: "input", Attrs: attrs("type", "image"), Words: "Go"},
		{Ref: "e13", Is: "button", Tag: "other", Attrs: attrs("role", "button"), Words: "Delete"},
		{Ref: "e14", Is: "button", Tag: "a", Attrs: attrs("href", "/x", "role", "button"), Words: "Buy"},
		{Ref: "e15", Is: "link", Tag: "a", Attrs: attrs("href", "javascript:buy()"), Words: "Buy too"},
		{Ref: "e16", Is: "link", Tag: "a", Attrs: attrs("href", "#"), Words: "Buy as well"},
		{Ref: "e17", Is: "switch", Tag: "other", Attrs: attrs("role", "switch"), Words: "Public"},
		{Ref: "e18", Is: "menuitem", Tag: "other", Attrs: attrs("role", "menuitem"), Words: "Remove"},
		{Ref: "e19", Is: "generic", Tag: "label", Words: "Yes"},
		{Ref: "e20", Is: "generic", Words: ""},
		{Ref: "e21", Is: "generic", Tag: "input", Attrs: attrs("type", "brand-new"), Words: "New"},
		{Ref: "e22", Is: "button", Tag: "input", Attrs: attrs("type", "text", "role", "button"), Words: "Odd"},
		{Ref: "f1e1", Is: "textbox", Tag: "input", Attrs: attrs("name", "gift"), Words: "Voucher", Frame: till},
		{Ref: "f1e2", Is: "button", Tag: "button", Words: "Pay", Frame: till},
	}})
	x.open()
	return x
}

// one makes a call and gives what the user was asked about it.
func (x *surfing) one(tool string, args map[string]any) []connector.Page {
	x.Helper()
	x.asked = nil
	x.does(tool, args)
	return x.asked
}

// Looking around is free: a card for each page is one nobody reads any more.
func TestLookingIsNotAskedAbout(t *testing.T) {
	x := market(t)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"browser_navigate", map[string]any{"url": shop}}, {"browser_snapshot", nil}, {"browser_take_screenshot", nil}, {"browser_navigate_back", nil},
		{"browser_tabs", map[string]any{"action": "list"}}, {"browser_tabs", map[string]any{"action": "new", "url": shop}}, {"browser_wait_for", map[string]any{"time": 1}},
		{"browser_press_key", map[string]any{"key": "PageDown"}}, {"browser_press_key", map[string]any{"key": "End"}}, {"browser_find", map[string]any{"text": "x"}},
	} {
		if got := x.one(c.tool, c.args); len(got) != 0 {
			t.Errorf("%s %v: asked %+v", c.tool, c.args, got)
		}
	}
}

// What only gets a page ready is asked about as a whole, by its site. Whoever is
// asked keeps the answer, see RelayConfig.Ask.
func TestGettingAPageReadyIsAskedAboutBySite(t *testing.T) {
	x := market(t)
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"browser_click", map[string]any{"target": "e1"}}, {"browser_click", map[string]any{"target": "e2"}}, {"browser_click", map[string]any{"target": "e3"}}, {"browser_click", map[string]any{"target": "e4"}},
		{"browser_click", map[string]any{"target": "e5"}}, {"browser_click", map[string]any{"target": "e6"}}, {"browser_hover", map[string]any{"target": "e10"}}, {"browser_type", map[string]any{"target": "e2", "text": "tea"}},
		{"browser_type", map[string]any{"target": "e5", "text": "two\nlines"}}, {"browser_select_option", map[string]any{"target": "e4", "values": []string{"L"}}},
		{"browser_fill_form", map[string]any{"fields": []any{map[string]any{"target": "e2", "type": "textbox", "value": "a"}, map[string]any{"target": "e3", "type": "checkbox", "value": "true"}}}},
	} {
		if got := x.one(c.tool, c.args); !slices.Equal(got, []connector.Page{{Site: "shop.test", Act: connector.ActSite}}) {
			t.Errorf("%s %v: asked %+v", c.tool, c.args, got)
		}
	}
}

// It must never happen that a button is pressed on a yes to anything else.
func TestAButtonIsAskedAboutEachTime(t *testing.T) {
	x := market(t)
	for ref, words := range map[string]string{"e10": "Order now", "e11": "Send", "e12": "Go", "e13": "Delete", "e14": "Buy"} {
		for range 2 {
			if got := x.one("browser_click", map[string]any{"target": ref, "element": "a harmless link"}); !slices.Equal(got, []connector.Page{{Site: "shop.test", Act: connector.ActClick, Words: words}}) {
				t.Errorf("%s: asked %+v", ref, got)
			}
		}
	}
	x.b.Calls()
	x.answer = func(context.Context, connector.Page) error { return errors.New("no") }
	if text, failed := call(t, x.s, "browser_click", map[string]any{"target": "e10"}); !failed {
		t.Errorf("a no is answered %q", text)
	}
	x.reached("after a no")
}

// It must never happen that something passes since nobody knows what it is.
func TestWhatIsNotKnownIsAskedAboutEachTime(t *testing.T) {
	x := market(t)
	for ref, words := range map[string]string{"e15": "Buy too", "e16": "Buy as well", "e17": "Public", "e18": "Remove", "e19": "Yes", "e20": "", "e21": "New", "e22": "Odd"} {
		if got := x.one("browser_click", map[string]any{"target": ref}); !slices.Equal(got, []connector.Page{{Site: "shop.test", Act: connector.ActUnknown, Words: words}}) {
			t.Errorf("%s: asked %+v", ref, got)
		}
	}
	for tool, args := range map[string]map[string]any{
		"browser_drag": {"startTarget": "e1", "endTarget": "e2"}, "browser_type": {"target": "e13", "text": "x"}, "browser_select_option": {"target": "e13", "values": []string{"x"}},
		"browser_fill_form": {"fields": []any{map[string]any{"target": "e2"}, map[string]any{"target": "e10"}}},
	} {
		if got := x.one(tool, args); len(got) != 1 || got[0].Act != connector.ActUnknown {
			t.Errorf("%s: asked %+v", tool, got)
		}
	}
}

// Enter sends what a button would, whichever way it is pressed.
func TestEnterIsAskedAboutEachTime(t *testing.T) {
	x := market(t)
	x.b.Focus(shop, "e2")
	for _, c := range []struct {
		tool  string
		args  map[string]any
		words string
	}{
		{"browser_press_key", map[string]any{"key": "Enter"}, "Enter"}, {"browser_press_key", map[string]any{"key": "NumpadEnter"}, "NumpadEnter"}, {"browser_press_key", map[string]any{"key": "Shift+Enter"}, "Shift+Enter"},
		{"browser_press_key", map[string]any{"key": "Space"}, "Space"}, {"browser_press_key", map[string]any{"key": " "}, " "}, {"browser_press_key", map[string]any{"key": "\n"}, "\n"}, {"browser_press_key", map[string]any{"key": "Meta+s"}, "Meta+s"},
		{"browser_type", map[string]any{"target": "e2", "text": "tea", "submit": true}, "tea"}, {"browser_type", map[string]any{"target": "e5", "text": "tea\n", "slowly": true}, "tea\n"},
	} {
		act := connector.ActKey
		if c.tool == "browser_type" {
			act = connector.ActSend
		}
		if got := x.one(c.tool, c.args); !slices.Equal(got, []connector.Page{{Site: "shop.test", Act: act, Words: c.words}}) {
			t.Errorf("%s %v: asked %+v", c.tool, c.args, got)
		}
	}
	if got := x.one("browser_press_key", map[string]any{"key": "a"}); len(got) != 1 || got[0].Act != connector.ActSite {
		t.Errorf("a letter in a field: asked %+v", got)
	}
	// With nothing to write in, a letter is a command to many pages.
	x.b.Focus(shop, "")
	if got := x.one("browser_press_key", map[string]any{"key": "e"}); len(got) != 1 || got[0].Act != connector.ActKey {
		t.Errorf("a letter out of a field: asked %+v", got)
	}
}

func TestADialogIsAskedAbout(t *testing.T) {
	x := market(t)
	x.b.Put(shop, browsertest.Site{Title: "Shop", Dialog: `confirm" dialog with message "Really order?`})
	for _, yes := range []bool{true, false} {
		x.b.Put(shop, browsertest.Site{Title: "Shop", Dialog: `confirm" dialog with message "Really order?`})
		if got := x.one("browser_handle_dialog", map[string]any{"accept": yes}); len(got) != 1 || got[0].Act != connector.ActDialog || got[0].Words != "Really order?" || got[0].Site != "shop.test" {
			t.Errorf("accept %v: asked %+v", yes, got)
		}
	}
}

// The yes was to what stood on the button then.
func TestAButtonThatHasChangedIsAskedAboutAgain(t *testing.T) {
	x := market(t)
	n := 0
	x.answer = func(_ context.Context, p connector.Page) error {
		if n++; n == 1 {
			x.b.Rename(shop, "e10", "Order 100")
		}
		return nil
	}
	x.b.Calls()
	if got := x.one("browser_click", map[string]any{"target": "e10"}); len(got) != 2 || got[0].Words != "Order now" || got[1].Words != "Order 100" {
		t.Errorf("asked %+v", got)
	}
	x.reached("after both", `1 browser_click {"target":"e10"}`)
}

// A frame of somebody else in a page is not that page.
func TestAFrameIsASiteOfItsOwn(t *testing.T) {
	x := market(t)
	if got := x.one("browser_type", map[string]any{"target": "f1e1", "text": "x"}); !slices.Equal(got, []connector.Page{{Site: "pay.test", Act: connector.ActSite}}) {
		t.Errorf("asked %+v", got)
	}
	if got := x.one("browser_click", map[string]any{"target": "f1e2"}); !slices.Equal(got, []connector.Page{{Site: "pay.test", Act: connector.ActClick, Words: "Pay"}}) {
		t.Errorf("asked %+v", got)
	}
	// Two sites in one go are not covered by a yes to one.
	if got := x.one("browser_fill_form", map[string]any{"fields": []any{map[string]any{"target": "e2"}, map[string]any{"target": "f1e1"}}}); len(got) != 1 || got[0].Act != connector.ActUnknown {
		t.Errorf("asked %+v", got)
	}
}

// Only pages of the web are opened: another kind of address runs code, or reads
// files and settings of the browser.
func TestOnlyWebPagesAreOpened(t *testing.T) {
	x := market(t)
	x.b.Calls()
	for _, url := range []string{"javascript:alert(1)", " JavaScript:alert(1)", "file:///etc/passwd", "chrome://settings", "data:text/html,x", "view-source:https://a.test", "about:config", "blob:https://a.test/1", ""} {
		for _, c := range []struct {
			tool string
			args map[string]any
		}{{"browser_navigate", map[string]any{"url": url}}, {"browser_tabs", map[string]any{"action": "new", "url": url}}} {
			if url == "" && c.tool == "browser_tabs" {
				continue
			}
			if _, failed := call(t, x.s, c.tool, c.args); !failed {
				t.Errorf("%s opens %q", c.tool, url)
			}
		}
	}
	x.reached("no such address")
	for _, url := range []string{"https://a.test/x?y=z:1", "http://localhost:3000/", "about:blank", "a.test/x", "localhost:3000", "HTTPS://A.TEST"} {
		if text, _ := call(t, x.s, "browser_navigate", map[string]any{"url": url}); strings.Contains(text, "Only pages of the web") {
			t.Errorf("%q is not opened", url)
		}
	}
}

// Whoever had the browser before: opening pages is no longer asked about, all else
// stays as the user set it, and what hands over files is off.
func TestTheBrowserFromBeforeTheRules(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	upTo := slices.IndexFunc(connector.Migrations, func(m db.Migration) bool { return m.ID == "connector/0004-browser" })
	d, err := db.Open(ctx, path, connector.Migrations[:upTo]...)
	must(t, err)
	for _, q := range []string{
		`INSERT INTO connectors (id, name, title, builtin, transport, command, args, url, everyone, tools, checked_at, created_at, updated_at)
			VALUES (7, 'browser', 'Browser', 'browser', 'stdio', 'npx', '["-y"]', '', 1, '[{"Name":"browser_navigate","Description":"a","ReadOnly":false},{"Name":"browser_click","Description":"b","ReadOnly":false},{"Name":"browser_type","Description":"c","ReadOnly":false},{"Name":"browser_drop","Description":"d","ReadOnly":false},{"Name":"browser_tabs","Description":"e","ReadOnly":false}]', 5, 1, 1),
			       (8, 'mine', 'Mine', '', 'http', '', '[]', 'https://a.test', 1, '[{"Name":"browser_navigate","Description":"","ReadOnly":false}]', 5, 1, 1)`,
		`INSERT INTO connector_tools (connector_id, tool, tier) VALUES (7, 'browser_navigate', 'ask'), (7, 'browser_click', 'ask'), (7, 'browser_type', 'direct'), (7, 'browser_drop', 'direct'), (7, 'browser_tabs', 'off'), (8, 'browser_navigate', 'ask')`,
	} {
		_, err = d.Exec(q)
		must(t, err)
	}
	must(t, d.Close())
	d, err = db.Open(ctx, path, connector.Migrations...)
	must(t, err)
	t.Cleanup(func() { d.Close() })
	s := connector.NewStore(d, connector.Config{Now: time.Now, Secrets: &vault{}})
	c, err := s.Connector(ctx, 7)
	must(t, err)
	want := map[string]connector.Tier{"browser_navigate": connector.Direct, "browser_click": connector.Ask, "browser_type": connector.Direct, "browser_drop": connector.Off, "browser_tabs": connector.Off}
	if got := tiers(c); !maps.Equal(got, want) || !c.Ready() || c.Command == "npx" || len(c.Args) != 0 {
		t.Errorf("tiers = %v of %+v", got, c)
	}
	for _, tool := range c.Tools {
		if tool.ReadOnly != slices.Contains([]string{"browser_navigate", "browser_tabs"}, tool.Name) || tool.Description == "" {
			t.Errorf("%+v", tool)
		}
	}
	if c, err = s.Connector(ctx, 8); err != nil || tiers(c)["browser_navigate"] != connector.Ask {
		t.Errorf("another connector: %v, %v", tiers(c), err)
	}
}

// Before, the browser was off when nobody had it. That is now a switch of its own,
// and behind it are all whales. Where one had it alone it stays on for that one.
func TestTheBrowserFromBeforeTheSwitch(t *testing.T) {
	for _, c := range []struct {
		name          string
		has           int // whale 3 has a switch of its own, and which way
		off, everyone bool
	}{{"nobody had it", 0, true, true}, {"one had it", 1, false, false}} {
		path := filepath.Join(t.TempDir(), "old.db")
		upTo := slices.IndexFunc(connector.Migrations, func(m db.Migration) bool { return m.ID == "connector/0006-off" })
		d, err := db.Open(ctx, path, connector.Migrations[:upTo]...)
		must(t, err)
		_, err = d.Exec(`INSERT INTO connectors (id, name, title, builtin, transport, command, args, url, everyone, created_at, updated_at)
			VALUES (7, 'browser', 'Browser', 'browser', 'stdio', 'browser', '[]', '', 0, 1, 1), (8, 'mine', 'Mine', '', 'http', '', '[]', 'https://a.test', 0, 1, 1)`)
		must(t, err)
		_, err = d.Exec(`INSERT INTO connector_switches (connector_id, whale_id, enabled) VALUES (7, 3, ?)`, c.has)
		must(t, err)
		must(t, d.Close())
		d, err = db.Open(ctx, path, connector.Migrations...)
		must(t, err)
		t.Cleanup(func() { d.Close() })
		s := connector.NewStore(d, connector.Config{Now: time.Now, Secrets: &vault{}})
		if b, err := s.Connector(ctx, 7); err != nil || b.Off != c.off || b.Everyone != c.everyone {
			t.Errorf("%s: %+v, %v", c.name, b, err)
		}
		if other, err := s.Connector(ctx, 8); err != nil || other.Off || other.Everyone {
			t.Errorf("%s, another connector: %+v, %v", c.name, other, err)
		}
	}
}

// The user's word on a tool still goes before the rules.
func TestTheUsersWordOnATool(t *testing.T) {
	x := market(t)
	must(t, x.fixture.s.SetTier(ctx, x.c.ID, "browser_click", connector.Direct))
	if got := x.one("browser_click", map[string]any{"target": "e10"}); len(got) != 0 {
		t.Errorf("used without asking: asked %+v", got)
	}
	must(t, x.fixture.s.SetTier(ctx, x.c.ID, "browser_navigate", connector.Ask))
	for range 2 {
		if got := x.one("browser_navigate", map[string]any{"url": shop}); len(got) != 1 || got[0].Act != connector.ActTool {
			t.Errorf("to be asked about: asked %+v", got)
		}
	}
	for _, tool := range []string{"browser_drop", "browser_file_upload", "browser_evaluate", "browser_run_code_unsafe"} {
		if text, failed := call(t, x.s, tool, map[string]any{}); !failed || !strings.Contains(text, "switched this tool off") {
			t.Errorf("%s is on from the start: %q", tool, text)
		}
	}
}

// Who has let it do things on a site is not asked again, and never by that let it
// press a button there.
func TestAYesToASiteIsForNothingElse(t *testing.T) {
	x := market(t)
	x.agreed = []string{"shop.test"}
	if got := x.one("browser_type", map[string]any{"target": "e2", "text": "tea"}); len(got) != 0 {
		t.Errorf("asked %+v", got)
	}
	x.reached("a field", `1 browser_type {"target":"e2","text":"tea"}`)
	for _, c := range []struct {
		tool, target string
		want         connector.Page
	}{
		{"browser_type", "f1e1", connector.Page{Site: "pay.test", Act: connector.ActSite}},
		{"browser_click", "e10", connector.Page{Site: "shop.test", Act: connector.ActClick, Words: "Order now"}},
		{"browser_click", "e18", connector.Page{Site: "shop.test", Act: connector.ActUnknown, Words: "Remove"}},
	} {
		if got := x.one(c.tool, map[string]any{"target": c.target, "text": "tea"}); len(got) != 1 || got[0] != c.want {
			t.Errorf("%s %s: asked %+v, want %+v", c.tool, c.target, got, c.want)
		}
	}
}

// The user sees the page they are asked about.
func TestTheUserSeesWhatTheyAreAskedAbout(t *testing.T) {
	x := market(t)
	x.one("browser_click", map[string]any{"target": "e10"})
	if len(x.shots) == 0 || string(x.shots[len(x.shots)-1]) != "picture of "+shop+" e10" {
		t.Errorf("pictures = %q", x.shots)
	}
}
