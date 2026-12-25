package dsh_test

import (
	"encoding/json"
	"errors"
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
		ID: "connector-" + id, Name: "@deepseek-ai/dsh-mcp-client", Inject: []string{"credentials"},
		Config: connector.RowConfig{
			ServerName: name, Transport: "streamable-http", URL: "http://127.0.0.1:7100/mcp", Headers: headers,
			ExpandTemplates: true, StartupTimeoutMs: 30_000, ToolCallTimeoutMs: 120_000,
		},
	}
}

func connectors(t *testing.T) []dsh.Connector {
	t.Helper()
	cs, err := dsh.Connectors([]connector.Row{
		connectorRow("1", "notes", map[string]string{"Authorization": "${credential:MYWHALE_SECRET_1}"}),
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
		Inject []string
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
		if in.Name == "@deepseek-ai/dsh-mcp-client" && in.ID != "mywhale-tools" && !slices.Equal(in.Inject, []string{"credentials"}) {
			t.Errorf("row %s lost its inject", in.ID)
		}
	}
	return byID
}

func equipped(t *testing.T) dsh.Config {
	t.Helper()
	a, b := whaleA(), whaleB()
	a.Tools = append(a.Tools, "skill")
	a.SkillDir = "/skills/xiaolan"
	a.Connectors = connectors(t)
	c := testConfig(a, b)
	c.Secrets = []string{"MYWHALE_SECRET_1=hunter2"}
	return c
}

func TestPatchKeepsSkillsAndConnectorsToTheirWhale(t *testing.T) {
	c := equipped(t)
	a, b := plugins(t, c, "xiaolan"), plugins(t, c, "xiaobai")
	if got := string(a["skill-filesystem"]); got != `{"customSkillDirs":["/skills/xiaolan"],"includeDefaultRoots":false}` {
		t.Errorf("skill-filesystem = %s, want only the whale's own folder", got)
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
	data, err := c.Patch()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "hunter2") {
		t.Error("a secret is in the patch, it belongs in the environment only")
	}
}

func TestComputerControlIsOffUnlessAWhaleHasIt(t *testing.T) {
	w := whaleB()
	w.Tools = append(w.Tools, "cua_run_code")
	rows := patchRows(t, testConfig(whaleA(), w))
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
		Limit json.RawMessage `json:"approvalTimeoutMs"`
		For   string          `json:"agentPreset"`
	}
	if err := json.Unmarshal(rows["cua-macos"].Config, &cua); err != nil || string(cua.Limit) != "false" || cua.For != "ptc" {
		t.Errorf("cua-macos = %s, %v", rows["cua-macos"].Config, err)
	}
	if got := string(plugins(t, testConfig(whaleA(), w), "xiaolan")["tool-registry-native"]); strings.Contains(got, "cua_run_code") {
		t.Errorf("the other whale may use the computer as well: %s", got)
	}
}

func TestPatchRejectsBadExtras(t *testing.T) {
	cases := []struct {
		name string
		edit func(*dsh.Config)
		want string
	}{
		{"skill tool without folder", func(c *dsh.Config) { c.Whales[0].SkillDir = "" }, "SkillDir"},
		{"relative skill folder", func(c *dsh.Config) { c.Whales[0].SkillDir = "skills" }, "SkillDir"},
		{"skill folder the whale can write", func(c *dsh.Config) { c.Whales[0].SkillDir = "/shared/skills" }, "rewrite"},
		{"skill folder in the work directory", func(c *dsh.Config) { c.Whales[0].SkillDir = "/whales/xiaolan/work/skills" }, "rewrite"},
		{"secret that is not there", func(c *dsh.Config) { c.Secrets = nil }, "MYWHALE_SECRET_1"},
		{"secret without a name", func(c *dsh.Config) { c.Secrets = append(c.Secrets, "hunter2") }, "Secrets"},
		{"secret that changes dsh", func(c *dsh.Config) { c.Secrets = append(c.Secrets, "DSH_HOME=hunter2") }, "DSH_HOME"},
		{"connector called like our server", func(c *dsh.Config) { c.Whales[0].Connectors[0].Name = "mywhale" }, "mywhale"},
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
			if strings.Contains(err.Error(), "hunter2") {
				t.Fatalf("error %q leaks a secret", err)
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

func TestForkGoesOnFromATurn(t *testing.T) {
	srv := dshtest.New(t)
	w := connectedWhale(t, "xiaolan")
	c := startClient(t, srv.Config(w))
	s := open(t, c, "xiaolan")
	send(t, s, "第一句")
	first, _ := next[dsh.TurnEnded](t, s)
	send(t, s, "第二句")
	next[dsh.TurnEnded](t, s)

	f, err := c.Fork(testContext(t), s.ID(), first.Seq)
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	if f.ID() == s.ID() || f.Whale() != "xiaolan" {
		t.Errorf("fork = %s of %s", f.ID(), f.Whale())
	}
	if got := srv.Permission(f.ID()); got != dsh.WorkspaceWrite {
		t.Errorf("the fork may do %q, want what the whale may", got)
	}
	send(t, f, "串里的话")
	_, events := next[dsh.TurnEnded](t, f)
	if got := only[dsh.PromptTaken](events); len(got) != 1 || got[0].Text != "串里的话" {
		t.Errorf("prompts = %+v, want only what was said in the fork", got)
	}
}

func TestSkillsListsWhatDSHAccepted(t *testing.T) {
	srv := dshtest.New(t)
	w := plainWhale()
	w.Tools = append(w.Tools, "skill")
	w.SkillDir = t.TempDir()
	c := startClient(t, srv.Config(w))
	s := open(t, c, "xiaolan")
	srv.SetSkills("xiaolan", "weekly-report")
	got, err := s.Skills(testContext(t))
	if err != nil || !slices.Equal(got, []string{"weekly-report"}) {
		t.Errorf("Skills = %v, %v", got, err)
	}
}
