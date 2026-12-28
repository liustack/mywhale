package dsh_test

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
)

// The rows are the ones package connector makes, so a change over there that
// this package cannot take shows up here.
func connectorRow(id, name string, headers map[string]string) connector.Row {
	return connector.Row{
		ID: "connector-" + id, Name: "@deepseek-ai/dsh-mcp-client",
		Config: connector.RowConfig{
			ServerName: name, Transport: "streamable-http", URL: "http://127.0.0.1:7100/mcp", Headers: headers,
			StartupTimeoutMs: 30_000, ToolCallTimeoutMs: 120_000,
		},
	}
}

func connectors(t *testing.T) []dsh.Connector {
	t.Helper()
	cs, err := dsh.Connectors([]connector.Row{
		connectorRow("1", "notes", map[string]string{"Authorization": "Bearer t0ken"}),
		connectorRow("2", "notes-old", nil),
	}, []string{
		connector.ToolName("notes", "find"), connector.ToolName("notes", "add note"),
		connector.ToolName("notes-old", strings.Repeat("x", 80)),
	})
	if err != nil {
		t.Fatalf("Connectors: %v", err)
	}
	return cs
}

func TestConnectorsSortToolsByServer(t *testing.T) {
	cs := connectors(t)
	if len(cs) != 2 || cs[0].Name != "notes" || cs[1].Name != "notes-old" || len(cs[0].Tools) != 2 || len(cs[1].Tools) != 1 {
		t.Fatalf("connectors = %+v", cs)
	}
	patient := connectorRow("1", "notes", nil)
	patient.Config.StartupTimeoutMs = 0
	for want, row := range map[string]connector.Row{
		"mcp__other__find": connectorRow("1", "notes", nil), // a tool nobody provides
		"startupTimeoutMs": patient,
	} {
		_, err := dsh.Connectors([]connector.Row{row}, []string{"mcp__other__find"})
		var bad *dsh.ConfigError
		if !errors.As(err, &bad) || !strings.Contains(err.Error(), want) {
			t.Errorf("Connectors: %v, want a *ConfigError about %s", err, want)
		}
	}
}

type presetConfig struct {
	Plugins []struct {
		ID     string
		Name   string
		Config json.RawMessage
	}
}

func plugins(t *testing.T, c dsh.Config, whale string) map[string]json.RawMessage {
	t.Helper()
	var p presetConfig
	if err := json.Unmarshal(patchRows(t, c)["preset-"+whale].Config, &p); err != nil {
		t.Fatal(err)
	}
	byID := map[string]json.RawMessage{}
	for _, in := range p.Plugins {
		byID[in.ID] = in.Config
	}
	return byID
}

func equipped(t *testing.T) dsh.Config {
	t.Helper()
	a, b := whaleA(), whaleB()
	a.Tools = append(a.Tools, "skill")
	a.SkillDirs = []string{"/skills/xiaolan", "/skills/installed"}
	a.Connectors = connectors(t)
	return testConfig(a, b)
}

func TestPatchKeepsSkillsAndConnectorsToTheirWhale(t *testing.T) {
	c := equipped(t)
	a, b := plugins(t, c, "xiaolan"), plugins(t, c, "xiaobai")
	if got := string(a["skill-filesystem"]); got != `{"customSkillDirs":["/skills/xiaolan","/skills/installed"],"includeDefaultRoots":false}` {
		t.Errorf("skill-filesystem = %s, want only the folders given", got)
	}
	if a["tool-skill"] == nil || a["connector-1"] == nil || a["connector-2"] == nil {
		t.Errorf("rows are missing, have %v", a)
	}
	for _, id := range []string{"skill-filesystem", "tool-skill", "connector-1", "mywhale-tools"} {
		if b[id] != nil {
			t.Errorf("the other whale has %s too", id)
		}
	}
	allow := func(raw json.RawMessage) []string {
		var v struct{ Allow []string }
		if err := json.Unmarshal(raw, &v); err != nil {
			t.Fatal(err)
		}
		return v.Allow
	}
	if got := allow(b["tool-registry-native"]); !slices.Equal(got, []string{"read"}) {
		t.Errorf("the other whale may use %v, want its own [read]", got)
	}
	for _, name := range []string{"skill", "mcp__notes__find", "bash"} {
		if !slices.Contains(allow(a["tool-registry-native"]), name) {
			t.Errorf("the whale may not use its own %s", name)
		}
	}
}

func TestComputerControlIsOffUnlessAWhaleHasIt(t *testing.T) {
	w := whaleB()
	w.Tools = append(w.Tools, "cua_run_code")
	withHelper := testConfig(whaleA(), w)
	withHelper.Helper = &dsh.Helper{Path: "/data/computer/Helper.app/Contents/MacOS/helper", Harness: "0.3.0-rc.5"}
	rows := patchRows(t, withHelper)
	for _, id := range []string{"ui-cua", "cua-runtime"} {
		if rows[id].Disabled {
			t.Errorf("row %s is off, the whale cannot use the computer", id)
		}
		if !patchRows(t, testConfig(whaleA()))[id].Disabled {
			t.Errorf("row %s is on without a whale that needs it", id)
		}
	}
	// Whether an app may be used is for the user to say, however long it takes.
	// By itself dsh takes half a minute of silence for a no.
	var cua struct {
		Limit  json.RawMessage `json:"approvalTimeoutMs"`
		For    string          `json:"agentPreset"`
		Helper string          `json:"helperPath"`
		Never  *bool           `json:"blockSystemInput"`
		Asks   *bool           `json:"requireSystemInputApproval"`
		Gap    struct {
			Hands struct {
				Quiet  int    `json:"quietForMs"`
				Wait   int    `json:"maxWaitMs"`
				Events string `json:"events"`
			} `json:"useSystemInput"`
		} `json:"inputGap"`
	}
	if err := json.Unmarshal(rows["cua-macos"].Config, &cua); err != nil || string(cua.Limit) != "false" || cua.For != "ptc" ||
		cua.Helper != "/data/computer/Helper.app/Contents/MacOS/helper" {
		t.Errorf("cua-macos = %s, %v, want our helper in it", rows["cua-macos"].Config, err)
	}
	// The mouse and the keyboard are the user's, who is at the computer too. A whale
	// may ask for them, dsh asks as well, and they are left alone while the user is
	// using them. Versions of dsh differ in what they do by themselves, so all of it
	// has to be there.
	if cua.Never == nil || *cua.Never || cua.Asks == nil || !*cua.Asks {
		t.Errorf("cua-macos = %s, want the user asked for the mouse and the keyboard", rows["cua-macos"].Config)
	}
	if g := cua.Gap.Hands; g.Quiet < 2000 || g.Wait < g.Quiet || g.Wait > 20_000 || g.Events != "all" {
		t.Errorf("a whale waits for the user's hands as %+v", g)
	}
	// These show the screen in the page of dsh, with a program ours has not got.
	for _, id := range []string{"app-cast", "frame-forwarding"} {
		if !rows[id].Disabled {
			t.Errorf("row %s is on", id)
		}
	}
	if got := string(plugins(t, withHelper, "xiaolan")["tool-registry-native"]); strings.Contains(got, "cua_run_code") {
		t.Errorf("the other whale may use the computer as well: %s", got)
	}
}

// Without helperPath dsh takes its own helper, which is somebody else in the
// lists of System Settings. That must not happen without a word.
func TestComputerControlNeedsOurHelper(t *testing.T) {
	w := whaleB()
	w.Tools = append(w.Tools, "cua_run_code")
	for name, helper := range map[string]*dsh.Helper{"none": nil, "relative": {Path: "Helper.app/x", Harness: "0.3.0-rc.5"}} {
		c := testConfig(w)
		c.Helper = helper
		_, err := c.Patch()
		var bad *dsh.ConfigError
		if !errors.As(err, &bad) || bad.Field != "Helper" {
			t.Errorf("%s: %v, want a *ConfigError about Helper", name, err)
		}
	}
}

func TestStartRefusesAHelperMadeForAnotherVersion(t *testing.T) {
	srv := dshtest.New(t)
	w := plainWhale()
	w.Tools = append(w.Tools, "cua_run_code")
	c := srv.Config(w)
	c.Helper.Harness = "0.2.9"
	_, err := dsh.Start(testContext(t), c)
	var other *dsh.HelperError
	if !errors.As(err, &other) || other.Harness != "0.2.9" {
		t.Fatalf("Start: %v, want a *HelperError", err)
	}
	// Whales without it do not care.
	c = srv.Config(plainWhale())
	c.Helper.Harness = "0.2.9"
	startClient(t, c)
}

// A release takes the version of dsh and the helper from one tree.
func TestTheHelperIsMadeForAVersionThatIsSupported(t *testing.T) {
	made, err := os.ReadFile("../cmd/computer/harness-version")
	if err != nil {
		t.Fatal(err)
	}
	srv := dshtest.New(t)
	srv.SetVersion(strings.TrimSpace(string(made)))
	startClient(t, srv.Config(plainWhale()))
}

func computerWhale() dsh.Whale {
	w := plainWhale()
	w.Tools = append(w.Tools, "cua_run_code")
	return w
}

func TestQuestionAboutAnAppNamesItAndItsCall(t *testing.T) {
	srv := dshtest.New(t)
	got := make(chan string, 1)
	srv.OnPrompt(func(turn *dshtest.Turn) { got <- turn.AskApp("Notes"); turn.Say("好了") })
	c := startClient(t, srv.Config(computerWhale()))
	s := open(t, c, "xiaolan")
	for yes, want := range map[bool]string{true: "Allow for this session", false: "Deny"} {
		send(t, s, "记一条")
		q, before := next[dsh.ComputerAsked](t, s)
		calls := only[dsh.ToolStarted](before)
		if len(calls) != 1 || calls[0].Name != "cua_run_code" || q.CallID != calls[0].CallID {
			t.Errorf("the question belongs to %q, want the call in %+v", q.CallID, calls)
		}
		if q.App != "Notes" || q.Bundle != "" {
			t.Fatalf("question = %+v, want one about Notes, whatever else is called so", q)
		}
		if err := s.Let(testContext(t), q.ID, yes); err != nil {
			t.Fatal(err)
		}
		if chosen := <-got; chosen != want {
			t.Errorf("dsh got %q, want %q", chosen, want)
		}
		next[dsh.TurnEnded](t, s)
	}
}

// Nothing is done with the computer before we said yes, to the call and then to each
// application it does something in. A yes counts for that one call.
func TestEveryCallThatControlsTheComputerAsksFirst(t *testing.T) {
	srv := dshtest.New(t)
	did := make(chan bool, 9)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		ran := turn.Operate(func(p *dshtest.Program) {
			did <- p.Open("Notes", "com.apple.Notes")
			did <- p.Do("click", "Notes", "com.apple.Notes")
			did <- p.Do("typeText", "Notes", "com.apple.Notes")
		})
		did <- ran
		turn.Say("好了")
	})
	c := startClient(t, srv.Config(computerWhale()))
	s := open(t, c, "xiaolan")
	let := func(app, bundle string, yes bool) {
		t.Helper()
		q, before := next[dsh.ComputerAsked](t, s)
		if q.App != app || q.Bundle != bundle || q.CallID == "" {
			t.Fatalf("asked %+v, want one about %q %q", q, app, bundle)
		}
		if calls := only[dsh.ToolStarted](before); len(calls) == 1 && calls[0].CallID != q.CallID {
			t.Errorf("asked about call %q, want %q", q.CallID, calls[0].CallID)
		}
		if err := s.Let(testContext(t), q.ID, yes); err != nil {
			t.Fatal(err)
		}
	}
	want := func(want ...bool) {
		t.Helper()
		next[dsh.TurnEnded](t, s)
		for i, w := range want {
			if got := <-did; got != w {
				t.Errorf("step %d: %v, want %v", i, got, w)
			}
		}
	}
	send(t, s, "记一条")
	let("", "", true)
	let("Notes", "", true) // dsh itself, once
	let("Notes", "com.apple.Notes", true)
	want(true, true, true, true)
	send(t, s, "再记一条")
	let("", "", true)
	let("Notes", "com.apple.Notes", false)
	want(true, false, false, true)
	send(t, s, "再来")
	let("", "", false)
	want(false)
}

// The user's own mouse and keyboard are asked about apart from the application, by our
// part and by dsh. Nothing is done with them before there was a yes to both.
func TestTheUsersMouseAndKeyboardAreAskedAbout(t *testing.T) {
	srv := dshtest.New(t)
	did := make(chan bool, 9)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Operate(func(p *dshtest.Program) {
			p.Open("Notes", "com.apple.Notes")
			did <- p.Reach("drag", "Notes", "com.apple.Notes")
			did <- p.Reach("click", "Notes", "com.apple.Notes")
		})
		turn.Say("好了")
	})
	c := startClient(t, srv.Config(computerWhale()))
	s := open(t, c, "xiaolan")
	let := func(want dsh.ComputerAsked, yes bool) (before []dsh.Event) {
		t.Helper()
		q, before := next[dsh.ComputerAsked](t, s)
		want.ID, want.CallID = q.ID, q.CallID
		if q != want || q.CallID == "" {
			t.Fatalf("asked %+v, want %+v", q, want)
		}
		if err := s.Let(testContext(t), q.ID, yes); err != nil {
			t.Fatal(err)
		}
		return before
	}
	reached := func(all []dsh.Event) (began, done int) {
		for _, w := range only[dsh.ComputerStepped](all) {
			if w.Pointer && w.Done {
				done++
			} else if w.Pointer {
				began++
			}
		}
		return began, done
	}
	notes := dsh.ComputerAsked{App: "Notes", Bundle: "com.apple.Notes"}
	mouse := dsh.ComputerAsked{App: "Notes", Bundle: "com.apple.Notes", Pointer: true}

	send(t, s, "拖一下")
	let(dsh.ComputerAsked{}, true)
	let(dsh.ComputerAsked{App: "Notes"}, true)
	let(notes, true)
	let(mouse, false)
	_, all := next[dsh.TurnEnded](t, s)
	if _, done := reached(all); done != 0 || <-did || <-did {
		t.Errorf("it was used %d times after a no", done)
	}

	send(t, s, "再拖一下")
	let(dsh.ComputerAsked{}, true)
	let(notes, true)
	all = let(mouse, true)
	all = append(all, let(dsh.ComputerAsked{Pointer: true}, false)...) // dsh itself
	_, rest := next[dsh.TurnEnded](t, s)
	if _, done := reached(append(all, rest...)); done != 0 || <-did || <-did {
		t.Errorf("it was used %d times after a no to dsh", done)
	}

	s = open(t, c, "xiaolan")
	send(t, s, "换一段对话再来")
	let(dsh.ComputerAsked{}, true)
	let(dsh.ComputerAsked{App: "Notes"}, true)
	all = let(notes, true)
	all = append(all, let(mouse, true)...)
	all = append(all, let(dsh.ComputerAsked{Pointer: true}, true)...)
	_, rest = next[dsh.TurnEnded](t, s)
	if began, done := reached(append(all, rest...)); began != 2 || done != 2 || !<-did || !<-did {
		t.Errorf("begun %d times and done %d times, want both steps", began, done)
	}
}

// What a whale is at comes out of the log. What it types does not.
func TestStepsAtTheComputerAreTold(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.Operate(func(p *dshtest.Program) {
			p.Open("Notes", "com.apple.Notes")
			p.Do("typeText", "Notes", "com.apple.Notes")
			p.Shoot("Notes", "com.apple.Notes", []byte("a picture"))
		})
		turn.Say("好了")
	})
	c := startClient(t, srv.Config(computerWhale()))
	s := open(t, c, "xiaolan")
	send(t, s, "记一条")
	var all []dsh.Event
	for range 3 {
		q, before := next[dsh.ComputerAsked](t, s)
		all = append(all, before...)
		if err := s.Let(testContext(t), q.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	_, rest := next[dsh.TurnEnded](t, s)
	all = append(all, rest...)
	call := only[dsh.ToolStarted](all)[0].CallID
	var got []string
	var picture string
	for _, w := range only[dsh.ComputerStepped](all) {
		got = append(got, w.Method+" "+w.App)
		if w.CallID != call {
			t.Errorf("%+v is not of call %s", w, call)
		}
		if w.Picture != "" {
			picture = w.Picture
		}
	}
	if want := []string{"getApp ", "typeText Notes", "screenshot Notes", "screenshot Notes"}; !slices.Equal(got, want) {
		t.Fatalf("steps = %q, want %q", got, want)
	}
	if data, err := s.Picture(testContext(t), picture); err != nil || string(data) != "a picture" {
		t.Errorf("picture %s = %q, %v", picture, data, err)
	}
}

// Our own part of dsh is in the configuration where a whale controls the computer,
// and the file it names is there before dsh starts.
func TestTheComputerComesWithOurPart(t *testing.T) {
	w := whaleB()
	w.Tools = append(w.Tools, "cua_run_code")
	c := testConfig(w)
	c.Helper = &dsh.Helper{Path: "/data/computer/Helper.app/Contents/MacOS/helper", Harness: "0.3.0-rc.5"}
	if n := strings.Count(patchText(t, c), "mywhale-computer.mjs"); n != 1 {
		t.Errorf("it is there %d times, want once", n)
	}
	if strings.Contains(patchText(t, testConfig(whaleA())), "mywhale-computer") {
		t.Error("it is there without a whale that needs it")
	}
	srv := dshtest.New(t)
	real := srv.Config(computerWhale())
	startClient(t, real)
	if text, err := os.ReadFile(filepath.Join(real.DataDir, "mywhale-computer.mjs")); err != nil || !strings.Contains(string(text), "tools/pre-execute") {
		t.Errorf("the file has %d bytes, %v", len(text), err)
	}
}

func patchText(t *testing.T, c dsh.Config) string {
	t.Helper()
	text, err := c.Patch()
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// What the model asks is not taken for a question of dsh or of ours, whatever it
// calls it.
func TestModelCannotAskAboutAnAppItself(t *testing.T) {
	for _, id := range []string{"cua-app-access", "cua-system-input", "mywhale-computer"} {
		srv := dshtest.New(t)
		srv.OnPrompt(func(turn *dshtest.Turn) { turn.Ask(dsh.Question{ID: id, Text: "Allow Notes?"}) })
		s := open(t, startClient(t, srv.Config(computerWhale())), "xiaolan")
		send(t, s, "问我")
		if q, before := next[dsh.QuestionAsked](t, s); len(q.Questions) != 1 || len(only[dsh.ComputerAsked](before)) > 0 {
			t.Errorf("question = %+v, taken for one of dsh", q)
		}
	}
}

// dsh introduces the feature with a notice in its own name, which sends the user
// to settings we do not have.
func TestNoticeOfDSHIsSettledWithoutTheUser(t *testing.T) {
	srv := dshtest.New(t)
	srv.OnPrompt(func(turn *dshtest.Turn) {
		turn.NoticeComputer()
		turn.Say("好了")
	})
	c := startClient(t, srv.Config(computerWhale()))
	s := open(t, c, "xiaolan")
	send(t, s, "记一条")
	end, events := next[dsh.TurnEnded](t, s)
	if end.Outcome != dsh.Completed {
		t.Errorf("end = %+v", end)
	}
	if asked := only[dsh.QuestionAsked](events); len(asked) != 0 {
		t.Errorf("the user was shown %+v", asked)
	}
}

func TestPatchRejectsBadExtras(t *testing.T) {
	cases := []struct {
		name string
		edit func(*dsh.Config)
		want string
	}{
		{"skill tool without folder", func(c *dsh.Config) { c.Whales[0].SkillDirs = nil }, "SkillDirs"},
		{"relative skill folder", func(c *dsh.Config) { c.Whales[0].SkillDirs = []string{"skills"} }, "SkillDirs"},
		{"skill folder in the work directory", func(c *dsh.Config) { c.Whales[0].SkillDirs[1] = "/whales/xiaolan/work/skills" }, "rewrite"},
		{"connector called like our server", func(c *dsh.Config) { c.Whales[0].Connectors[0].Name = "mywhale" }, "mywhale"},
		{"connector called like our other server", func(c *dsh.Config) { c.Whales[0].Connectors[0].Name = "mywhale-kit" }, "mywhale-kit"},
		{"connector made by hand", func(c *dsh.Config) {
			c.Whales[0].Connectors = []dsh.Connector{{Name: "x", Row: []byte("{}")}}
		}, "not made by"},
		{"two connectors of one name", func(c *dsh.Config) {
			c.Whales[0].Connectors = append(c.Whales[0].Connectors, c.Whales[0].Connectors[0])
		}, "twice"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := equipped(t)
			tc.edit(&c)
			_, err := c.Patch()
			var bad *dsh.ConfigError
			if !errors.As(err, &bad) || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Patch: %v, want a *ConfigError about %s", err, tc.want)
			}
		})
	}
}

func connectedWhale(t *testing.T, id string) dsh.Whale {
	cs, err := dsh.Connectors([]connector.Row{connectorRow("1", "notes", nil), connectorRow("2", "mail", nil)},
		[]string{"mcp__notes__find", "mcp__notes__add", "mcp__mail__send"})
	if err != nil {
		t.Fatal(err)
	}
	return dsh.Whale{ID: id, Tools: []string{"read"}, Connectors: cs}
}

func open(t *testing.T, c *dsh.Client, whale string) *dsh.Session {
	t.Helper()
	s, err := c.NewSession(testContext(t), dsh.SessionOptions{Whale: whale})
	if err != nil {
		t.Fatalf("NewSession for %s: %v", whale, err)
	}
	return s
}

func TestMissingConnectorIsReportedAndStopsNobody(t *testing.T) {
	srv := dshtest.New(t)
	srv.CutConnector("xiaolan", "mail")
	c := startClient(t, srv.Config(connectedWhale(t, "xiaolan"), connectedWhale(t, "xiaobai")))
	s, other := open(t, c, "xiaolan"), open(t, c, "xiaobai")

	send(t, s, "在吗")
	checked, _ := next[dsh.ConnectorsChecked](t, s)
	if len(checked.Missing) != 1 || checked.Missing[0].Name != "mail" || !checked.Missing[0].Gone ||
		!slices.Equal(checked.Missing[0].Tools, []string{"mcp__mail__send"}) {
		t.Fatalf("missing = %+v, want all of mail", checked.Missing)
	}
	if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Completed {
		t.Errorf("end = %+v, the turn goes on without the connector", end)
	}
	send(t, other, "在吗")
	if checked, _ := next[dsh.ConnectorsChecked](t, other); len(checked.Missing) != 0 {
		t.Errorf("the other whale misses %+v, want nothing", checked.Missing)
	}

	// It comes back, and another one loses a part.
	srv.RestoreConnector("xiaolan", "mail")
	srv.HideTool("mcp__notes__add")
	send(t, s, "再来")
	checked, _ = next[dsh.ConnectorsChecked](t, s)
	if len(checked.Missing) != 1 || checked.Missing[0].Name != "notes" || checked.Missing[0].Gone ||
		!slices.Equal(checked.Missing[0].Tools, []string{"mcp__notes__add"}) {
		t.Errorf("missing = %+v, want one tool of notes", checked.Missing)
	}
	next[dsh.TurnEnded](t, s)
	if c.Err() != nil || c.WhaleErr("xiaolan") != nil {
		t.Errorf("the client stopped: %v, %v", c.Err(), c.WhaleErr("xiaolan"))
	}
}

// dsh says which tools there are only when that changes. Someone who opens the
// session again would otherwise take the connector for present.
func TestReopenedSessionRepeatsMissingConnectors(t *testing.T) {
	srv := dshtest.New(t)
	srv.CutConnector("xiaolan", "mail")
	c := startClient(t, srv.Config(connectedWhale(t, "xiaolan")))
	s := open(t, c, "xiaolan")
	send(t, s, "在吗")
	end, _ := next[dsh.TurnEnded](t, s)
	s.Close()
	s, err := c.OpenSession(testContext(t), s.ID(), end.Seq)
	if err != nil {
		t.Fatal(err)
	}
	if checked, _ := next[dsh.ConnectorsChecked](t, s); len(checked.Missing) != 1 || checked.Missing[0].Name != "mail" {
		t.Errorf("missing = %+v, want mail", checked.Missing)
	}
}

// What an earlier dsh had says nothing about this one.
func TestHistoryDoesNotReportConnectors(t *testing.T) {
	srv := dshtest.New(t)
	srv.CutConnector("xiaolan", "mail")
	cfg := srv.Config(connectedWhale(t, "xiaolan"))
	c := startClient(t, cfg)
	s := open(t, c, "xiaolan")
	send(t, s, "在吗")
	next[dsh.TurnEnded](t, s)
	srv.Crash()
	<-c.Done()
	srv.RestoreConnector("xiaolan", "mail")
	s, err := startClient(t, cfg).OpenSession(testContext(t), s.ID(), -1)
	if err != nil {
		t.Fatal(err)
	}
	send(t, s, "再来")
	_, old := next[dsh.TurnEnded](t, s)
	_, events := next[dsh.TurnEnded](t, s)
	if got := only[dsh.ConnectorsChecked](old); len(got) != 0 {
		t.Errorf("history says %+v about connectors, want nothing", got)
	}
	if got := only[dsh.ConnectorsChecked](events); len(got) != 1 || len(got[0].Missing) != 0 {
		t.Errorf("checks = %+v, want one that finds everything", got)
	}
}

func TestSkillsListsWhatDSHAccepted(t *testing.T) {
	srv := dshtest.New(t)
	w := plainWhale()
	w.Tools = append(w.Tools, "skill")
	w.SkillDirs = []string{t.TempDir()}
	c := startClient(t, srv.Config(w))
	s := open(t, c, "xiaolan")
	srv.SetSkills("xiaolan", "weekly-report")
	got, err := s.Skills(testContext(t))
	if err != nil || !slices.Equal(got, []string{"weekly-report"}) {
		t.Errorf("Skills = %v, %v", got, err)
	}
}

// browserWhale has a connector whose tools the model loads when it needs them, as
// package connector writes the browser.
func browserWhale(t *testing.T) dsh.Whale {
	t.Helper()
	row := connectorRow("7", "browser", nil)
	row.Config.ToolLoading = "on-demand"
	cs, err := dsh.Connectors([]connector.Row{row}, []string{"mcp__browser__browser_navigate", "mcp__browser__browser_click"})
	if err != nil {
		t.Fatal(err)
	}
	w := plainWhale()
	w.Connectors = cs
	return w
}

// Of a connector that is loaded on demand the model is shown what loads it, and
// the others once they are loaded. Neither is wrong, and the connector is there.
func TestToolsOfAConnectorComeWhenTheyAreLoaded(t *testing.T) {
	srv := dshtest.New(t)
	cfg := srv.Config(browserWhale(t))
	var allow struct{ Allow []string }
	if err := json.Unmarshal(plugins(t, cfg, "xiaolan")["tool-registry-native"], &allow); err != nil {
		t.Fatal(err)
	}
	allowed := allow.Allow
	for _, name := range []string{"mcp__browser__load_tools", "mcp__browser__browser_navigate", "mcp__browser__browser_click"} {
		if !slices.Contains(allowed, name) {
			t.Errorf("%s is not allowed: %v", name, allowed)
		}
	}
	c := startClient(t, cfg)
	s := open(t, c, "xiaolan")
	const load, navigate = "mcp__browser__load_tools", "mcp__browser__browser_navigate"
	var before, after []string
	srv.OnPrompt(func(turn *dshtest.Turn) {
		before = turn.Shown()
		turn.LoadFrom("browser", "browser_navigate")
		after = turn.Shown()
	})
	send(t, s, "打开 example.com")
	for _, when := range []string{"before", "after"} {
		if checked, _ := next[dsh.ConnectorsChecked](t, s); len(checked.Missing) != 0 {
			t.Errorf("%s it is loaded the model misses %+v", when, checked.Missing)
		}
	}
	if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Completed || c.WhaleErr("xiaolan") != nil {
		t.Fatalf("end = %+v, %v", end, c.WhaleErr("xiaolan"))
	}
	if !slices.Contains(before, load) || slices.Contains(before, navigate) || !slices.Contains(after, navigate) || slices.Contains(after, "mcp__browser__browser_click") {
		t.Errorf("shown %v, and then %v", before, after)
	}
}

// Without what loads them the model has none of the tools of such a connector.
func TestAConnectorWithNothingToLoadItIsMissing(t *testing.T) {
	srv := dshtest.New(t)
	srv.HideTool("mcp__browser__load_tools")
	c := startClient(t, srv.Config(browserWhale(t)))
	s := open(t, c, "xiaolan")
	send(t, s, "在吗")
	checked, _ := next[dsh.ConnectorsChecked](t, s)
	if len(checked.Missing) != 1 || checked.Missing[0].Name != "browser" || !checked.Missing[0].Gone {
		t.Errorf("missing = %+v, want all of the browser", checked.Missing)
	}
	if end, _ := next[dsh.TurnEnded](t, s); end.Outcome != dsh.Completed || c.WhaleErr("xiaolan") != nil {
		t.Errorf("end = %+v, %v: the whale goes on without it", end, c.WhaleErr("xiaolan"))
	}
}
