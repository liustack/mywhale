package dsh_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/liustack/mywhale/dsh"
)

var update = flag.Bool("update", false, "rewrite the golden files")

func whaleA() dsh.Whale {
	return dsh.Whale{
		ID:         "xiaolan",
		Name:       "小蓝",
		Persona:    "你是小蓝，一头鲸鱼。",
		Home:       "/whales/xiaolan",
		Permission: dsh.WorkspaceWrite,
		Tools: []string{
			"bash", "job_list", "job_output", "job_kill",
			"read", "read_image", "write", "edit", "apply_patch",
			"glob", "grep", "ask_user_question", "web_search", "web_fetch",
			"mcp__mywhale__memory_search",
		},
		ToolServer: &dsh.ToolServer{URL: "http://127.0.0.1:7000/mcp", Token: "token-a"},
		Kit: &dsh.Kit{
			ToolServer: dsh.ToolServer{URL: "http://127.0.0.1:7000/kit", Token: "token-a"},
			Tools:      []string{"mcp__mywhale-kit__routine_create"},
		},
	}
}

func whaleB() dsh.Whale {
	return dsh.Whale{
		ID:         "xiaobai",
		Name:       "小白",
		Persona:    "你是小白。",
		Permission: dsh.ReadOnly,
		Tools:      []string{"read"},
	}
}

func testConfig(whales ...dsh.Whale) dsh.Config {
	return dsh.Config{
		DataDir:         "/data/dsh",
		RulesDir:        "/data/rules",
		CredentialsFile: "/creds/.credentials.yaml",
		Model:           "deepseek-flash",
		Whales:          whales,
	}
}

type row struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Disabled bool            `json:"disabled"`
	Config   json.RawMessage `json:"config"`
	Insert   []row           `json:"insert"`
}

func patchRows(t *testing.T, c dsh.Config) map[string]row {
	t.Helper()
	data, err := c.Patch()
	if err != nil {
		t.Fatalf("Patch: %v", err)
	}
	var flat bytes.Buffer
	if err := json.Compact(&flat, data); err != nil {
		t.Fatalf("patch is not JSON: %v", err)
	}
	var rows []row
	if err := json.Unmarshal(flat.Bytes(), &rows); err != nil {
		t.Fatalf("patch is not a JSON list of rows: %v", err)
	}
	byID := map[string]row{}
	for _, r := range rows {
		for _, in := range r.Insert {
			byID[in.ID] = in
		}
		if r.ID != "" {
			byID[r.ID] = r
		}
	}
	return byID
}

// A patch block replaces the whole block it names, so a field that goes missing
// silently falls back to a dsh default. The golden file pins every field.
func TestPatchMatchesGolden(t *testing.T) {
	got, err := equipped(t).Patch()
	if err != nil {
		t.Fatalf("Patch: %v", err)
	}
	path := filepath.Join("testdata", "patch.golden.json")
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	if string(got) != string(want) {
		t.Fatalf("patch differs from %s, rerun with -update and review the diff\ngot:\n%s", path, got)
	}
}

// A session writes only where it works. No folder is open to every whale.
func TestPatchHasNoSharedWritableList(t *testing.T) {
	rows := patchRows(t, testConfig(whaleA(), whaleB()))
	if got := string(rows["sandbox-policy"].Config); got != `{"additionalWritableRoots":[],"mode":"read-only"}` {
		t.Errorf("sandbox-policy config = %s", got)
	}
}

// A task in a git worktree commits to the .git of the repository, which is not
// in the worktree. dsh's own part lets that one session write there.
func TestPatchLetsATaskInAWorktreeCommit(t *testing.T) {
	r, ok := patchRows(t, testConfig(whaleA()))["sandbox-policy-git"]
	if !ok || r.Name != "@deepseek-ai/dsh-sandbox-policy-git" || r.Disabled {
		t.Errorf("row %+v, there: %v", r, ok)
	}
}

func TestPatchTurnsOffUploadTelemetryAndInstallPathLeak(t *testing.T) {
	rows := patchRows(t, testConfig(whaleA()))
	if got := string(rows["session-log-deepseek"].Config); got != `{"enabled":false}` {
		t.Errorf("session-log-deepseek config = %s, want uploads off", got)
	}
	if got := string(rows["session-telemetry-otel"].Config); got != `{"mode":"DISABLED"}` {
		t.Errorf("session-telemetry-otel config = %s, want telemetry off", got)
	}
	// harness-dev-context sends the install path, which holds the user name, to the model.
	for _, id := range []string{"harness-dev-context", "desktop-product-telemetry", "product-analytics"} {
		if !rows[id].Disabled {
			t.Errorf("row %s is not disabled", id)
		}
	}
}

func TestPatchTurnsOffToolRowsBesidesTheAllowList(t *testing.T) {
	rows := patchRows(t, testConfig(whaleB()))
	var allow struct{ Allow []string }
	if err := json.Unmarshal(rows["tool-registry-native"].Config, &allow); err != nil {
		t.Fatal(err)
	}
	if len(allow.Allow) != 1 || allow.Allow[0] != "read" {
		t.Errorf("allow = %v, want [read]", allow.Allow)
	}
	for _, id := range []string{"cua-runtime", "schedule", "goal", "subagent", "plugin-manager", "preset-standard"} {
		if !rows[id].Disabled {
			t.Errorf("row %s is not disabled, its description would still reach the model", id)
		}
	}
	preset := string(rows["preset-xiaobai"].Config)
	for _, absent := range []string{"dsh-tool-bash", "dsh-tool-jobs", "dsh-tool-web", "dsh-mcp-client"} {
		if strings.Contains(preset, absent) {
			t.Errorf("a read-only toolset still installs %s", absent)
		}
	}
	if !strings.Contains(preset, `"write":false`) {
		t.Errorf("preset does not switch the write tool off: %s", preset)
	}
}

func TestPatchBreaksUpTemplateBracesInPersona(t *testing.T) {
	w := whaleB()
	w.Persona = "回答里用 {{name}} 和 {{{x}}} 占位"
	preset := string(patchRows(t, testConfig(w))["preset-xiaobai"].Config)
	if strings.Contains(preset, "{{") {
		t.Fatalf("persona still holds {{, dsh would fail every turn: %s", preset)
	}
	if !strings.Contains(preset, "name") {
		t.Fatalf("persona text was lost: %s", preset)
	}
}

func TestBashWithoutJobToolsNeverMovesToTheBackground(t *testing.T) {
	w := whaleB()
	w.Tools = []string{"bash"}
	preset := string(patchRows(t, testConfig(w))["preset-xiaobai"].Config)
	if !strings.Contains(preset, `"enableRunInBackground":false`) || !strings.Contains(preset, `"promoteOnTimeout":false`) {
		t.Fatalf("bash can start background commands the whale has no tool to end: %s", preset)
	}
}

func TestPatchRejectsBadConfig(t *testing.T) {
	cases := []struct {
		name string
		edit func(*dsh.Config)
		want string
	}{
		{"no whales", func(c *dsh.Config) { c.Whales = nil }, "at least one whale"},
		{"relative data dir", func(c *dsh.Config) { c.DataDir = "data" }, "DataDir"},
		{"empty rules dir", func(c *dsh.Config) { c.RulesDir = "" }, "RulesDir"},
		{"empty credentials", func(c *dsh.Config) { c.CredentialsFile = "" }, "CredentialsFile"},
		{"empty model", func(c *dsh.Config) { c.Model = "" }, "Model"},
		{"bad id", func(c *dsh.Config) { c.Whales[0].ID = "小蓝" }, "ID"},
		{"duplicate id", func(c *dsh.Config) { c.Whales = append(c.Whales, c.Whales[0]) }, "twice"},
		{"no persona", func(c *dsh.Config) { c.Whales[0].Persona = " " }, "Persona"},
		{"no permission", func(c *dsh.Config) { c.Whales[0].Permission = "" }, "Permission"},
		{"unknown tool", func(c *dsh.Config) { c.Whales[0].Tools = []string{"spawn_agent"} }, "spawn_agent"},
		{"half of the job tools", func(c *dsh.Config) { c.Whales[0].Tools = []string{"bash", "job_list"} }, "job_kill"},
		{"own tool without server", func(c *dsh.Config) { c.Whales[0].ToolServer = nil }, "ToolServer"},
		{"server without own tools", func(c *dsh.Config) { c.Whales[0].Tools = []string{"read"} }, "ToolServer"},
		{"remote tool server", func(c *dsh.Config) { c.Whales[0].ToolServer.URL = "http://example.com/mcp" }, "loopback"},
		{"tool server without token", func(c *dsh.Config) { c.Whales[0].ToolServer.Token = "" }, "Token"},
		{"remote kit", func(c *dsh.Config) { c.Whales[0].Kit.URL = "http://example.com/kit" }, "loopback"},
		{"kit without token", func(c *dsh.Config) { c.Whales[0].Kit.Token = "" }, "Token"},
		{"kit without tools", func(c *dsh.Config) { c.Whales[0].Kit.Tools = nil }, "Kit.Tools"},
		{"kit with a standing tool", func(c *dsh.Config) { c.Whales[0].Kit.Tools = []string{"mcp__mywhale__memory_search"} }, "Kit.Tools"},
		{"kit that names what loads it", func(c *dsh.Config) { c.Whales[0].Kit.Tools = []string{"mcp__mywhale-kit__load_tools"} }, "Kit.Tools"},
		{"kit tool among the standing", func(c *dsh.Config) { c.Whales[0].Tools = append(c.Whales[0].Tools, "mcp__mywhale-kit__routine_create") }, "routine_create"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := testConfig(whaleA())
			tc.edit(&c)
			_, err := c.Patch()
			var bad *dsh.ConfigError
			if !errors.As(err, &bad) {
				t.Fatalf("Patch error = %v, want a *ConfigError", err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %q does not mention %q", err, tc.want)
			}
			if strings.Contains(err.Error(), "token-a") {
				t.Fatalf("error %q leaks the tool token", err)
			}
		})
	}
}

func TestWriteBriefingLaysOutTheHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "xiaolan")
	for _, text := range []string{"第一版", "第二版"} {
		if err := dsh.WriteBriefing(home, "xiaolan", text); err != nil {
			t.Fatalf("WriteBriefing: %v", err)
		}
		got, err := os.ReadFile(filepath.Join(home, "xiaolan.briefing.md"))
		if err != nil || string(got) != text {
			t.Fatalf("briefing = %q, %v, want %q", got, err, text)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".whale-root")); err != nil {
		t.Errorf("no root marker: %v", err)
	}
}
