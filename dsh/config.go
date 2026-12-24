package dsh

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// Provider is the dsh model channel that uses the DeepSeek account login.
const Provider = "deepseek-account"

// Permission says what a session may change without asking.
type Permission string

// Permission levels, from narrowest to widest.
const (
	ReadOnly         Permission = "read-only"
	WorkspaceWrite   Permission = "workspace-write"
	DangerFullAccess Permission = "danger-full-access"
)

// Config describes one dsh process and the whales that share it.
type Config struct {
	// DataDir holds everything dsh stores: sessions, attachments, caches.
	// It must be ours alone, never ~/.dsh.
	DataDir string
	// RulesDir is where dsh looks for the shared AGENTS.md. Pointing it at our
	// own directory keeps the user's ~/.agents/AGENTS.md out of every request.
	RulesDir string
	// CredentialsFile is the login file shared with DeepSeek Harness desktop.
	// It must be the real file. dsh replaces it by rename, which would turn a
	// symlink into a private copy.
	CredentialsFile string
	// Model is a model id of the deepseek-account channel.
	Model string
	// WritableDirs are writable in addition to each session's work directory.
	// dsh keeps one list per process, so every whale gets all of them.
	WritableDirs []string
	Whales       []Whale

	// Command runs dsh. Empty means "dsh" from PATH.
	Command []string
	// Env is the environment dsh starts from. Nil means this process's
	// environment without its DSH_ variables.
	Env []string
	// Launcher replaces the real process in tests, see package dshtest.
	Launcher Launcher
}

// Whale is one long-lived role. It becomes a dsh agent preset.
type Whale struct {
	// ID names the preset. Sessions remember it, so it must never change.
	ID   string
	Name string
	// Persona opens the system prompt. A session keeps the persona it was
	// created with until dsh restarts.
	Persona string
	// Home holds the whale's standing material, written with WriteBriefing.
	// Optional. Sessions see it only when their work directory is inside Home.
	Home string
	// Tools lists every tool the model may see, no more and no less.
	Tools []string
	// ToolServer provides the tools named ToolPrefix + name.
	ToolServer *ToolServer
	Permission Permission
}

// ToolServer is our own MCP server on this machine.
type ToolServer struct {
	URL   string
	Token string
}

// ToolPrefix starts the name of every tool that comes from a ToolServer.
const ToolPrefix = "mcp__" + toolServerName + "__"

const (
	toolServerName = "mywhale"
	rootMarker     = ".whale-root"
	briefingFile   = "AGENTS.md"
)

// ConfigError says which setting is wrong.
type ConfigError struct {
	Field   string
	Problem string
}

func (e *ConfigError) Error() string { return "dsh config: " + e.Field + " " + e.Problem }

func bad(field, format string, args ...any) error {
	return &ConfigError{Field: field, Problem: fmt.Sprintf(format, args...)}
}

// disabledRows are shipped dsh parts mywhale does not use. The allow list
// already keeps their tools away, but their descriptions would still reach the
// model, and several of them act on their own.
var disabledRows = []string{
	// Sends the install path to the model, which contains the user name.
	"harness-dev-context",
	// Product telemetry. Off for dsh web in 0.3, on by default from 0.4.
	"desktop-product-telemetry", "product-analytics",
	// Spends an extra model call per session on a title we do not show.
	"session-title-llm",
	// Work that starts or spends without mywhale knowing.
	"schedule", "goal", "goal-round-driver", "agent-team", "tool-agent-team",
	"subagent", "subagent-spawn-in-process", "subagent-fork-in-process",
	"subagent-model-selection-settings",
	// Computer control and running code outside the sandboxed tools.
	"ui-cua", "cua-runtime", "ptc-runtime", "cordis-host-runner", "terminal-controller",
	// Changing dsh from inside dsh.
	"plugin-manager", "config-editor", "settings", "plugin-inventory",
	"mcp-manager", "mcp-account", "mcp-resources", "upstream-skills", "skill-office", "office-kit",
	// Pieces of the dsh web page.
	"action-cards", "client-ui-action-cards",
	"creation-recommendations", "client-ui-creation-recommendations",
	"plugin-recommendations", "client-ui-plugin-recommendations",
	"command-feedback", "workspace-changes", "ui-deliverables", "deliverable-file-references",
	"deepseek-chat-import", "message-feedback", "message-quotes", "session-log-download",
	"open-in-app", "session-reference", "session-turn-outline", "session-stats",
	"device-hub", "cli-account", "llm-pi-ai",
	// The presets dsh ships. Only our whales remain.
	"preset-standard", "preset-chat", "preset-ptc", "preset-minimal", "preset-cordis",
}

type patchRow struct {
	ID       string     `json:"id,omitempty"`
	Name     string     `json:"name,omitempty"`
	Group    bool       `json:"group,omitempty"`
	Isolate  obj        `json:"isolate,omitempty"`
	Disabled bool       `json:"disabled,omitempty"`
	Config   any        `json:"config,omitempty"`
	Insert   []patchRow `json:"insert,omitempty"`
}

type obj = map[string]any

// Patch returns the dsh configuration patch as JSON, which dsh reads as YAML.
//
// A block's config replaces the shipped one whole. Every block therefore
// spells out each field it depends on, even where the value is the default.
func (c Config) Patch() ([]byte, error) {
	if err := c.validate(); err != nil {
		return nil, err
	}
	writable := c.WritableDirs
	if writable == nil {
		writable = []string{}
	}
	rows := []patchRow{
		{ID: "credentials", Config: obj{"path": c.CredentialsFile}},
		{ID: "agent-default-model", Config: obj{"provider": Provider, "model": c.Model}},
		{ID: "session-log-deepseek", Config: obj{"enabled": false}},
		{ID: "session-telemetry-otel", Config: obj{"mode": "DISABLED"}},
		// Each session is given its whale's level right after it opens. Until
		// then, and if that ever fails, it can only read.
		{ID: "sandbox-policy", Config: obj{"mode": ReadOnly, "additionalWritableRoots": writable}},
		{ID: "agent-preset-registry", Config: obj{"default": c.Whales[0].ID}},
		{ID: "system-prompt", Config: obj{"includeHarnessIdentity": false, "personaPrefix": ""}},
		{ID: "tool-registry-native", Config: obj{"allow": c.allTools()}},
	}
	for _, id := range disabledRows {
		rows = append(rows, patchRow{ID: id, Disabled: true})
	}
	var presets []patchRow
	for i, w := range c.Whales {
		presets = append(presets, w.preset(i))
	}
	rows = append(rows, patchRow{Insert: presets})
	out, err := json.MarshalIndent(rows, "", " ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// secrets must not show up in errors, which end up on screen and in logs.
func (c Config) secrets() []string {
	var all []string
	for _, w := range c.Whales {
		if w.ToolServer != nil {
			all = append(all, w.ToolServer.Token)
		}
	}
	return all
}

func (c Config) allTools() []string {
	var all []string
	for _, w := range c.Whales {
		all = append(all, w.Tools...)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

func (w Whale) preset(order int) patchRow {
	has := func(name string) bool { return slices.Contains(w.Tools, name) }
	part := func(id string, config any) patchRow {
		return patchRow{ID: id, Name: "@deepseek-ai/dsh-" + id, Config: config}
	}
	parts := []patchRow{
		part("persona", obj{"prefix": plainText(w.Persona)}),
		// Without the marker dsh climbs to the nearest .git and reads every
		// AGENTS.md on the way.
		part("agent-instructions", obj{"maxBytes": 65536, "projectRootMarkers": []string{rootMarker}}),
	}
	if has("bash") {
		background := has("job_kill")
		parts = append(parts, part("tool-bash", obj{
			"enableRunInBackground": background, "promoteOnTimeout": background,
		}))
	}
	if has("read") || has("read_image") || has("write") || has("edit") || has("apply_patch") {
		parts = append(parts, part("tool-fs", obj{
			"read": has("read"), "readImage": has("read_image"),
			"write": has("write"), "edit": has("edit"), "applyPatch": has("apply_patch"),
		}))
	}
	if has("glob") {
		parts = append(parts, part("tool-fs-search", obj{"sampleOverCapGlobResults": false}))
	}
	if has("job_list") {
		parts = append(parts, part("tool-jobs", nil))
	}
	if has("ask_user_question") {
		parts = append(parts, part("tool-ask-user", nil))
	}
	if has("web_search") || has("web_fetch") {
		parts = append(parts, part("tool-web", obj{
			"search": has("web_search"), "fetch": has("web_fetch"), "searchTimeoutMs": 60000,
		}))
	}
	parts = append(parts, patchRow{
		ID: "compaction", Name: "cordis:group", Group: true,
		Isolate: obj{"compaction": true, "toolResultPruner": true},
		Config: []patchRow{
			part("compaction-basic", obj{"thresholdRatio": 0.8, "headroomTokens": 65536}),
			part("command-compact", nil),
			{
				ID: "tool-result-pruner", Name: "@deepseek-ai/dsh-compaction-tool-result-pruner",
				Config: obj{"thresholdChars": 8192, "headChars": 4096, "tailChars": 1024},
			},
		},
	})
	if s := w.ToolServer; s != nil {
		parts = append(parts, patchRow{
			ID: "mywhale-tools", Name: "@deepseek-ai/dsh-mcp-client",
			Config: obj{
				"serverName": toolServerName, "transport": "streamable-http", "url": s.URL,
				"headers": obj{"Authorization": "Bearer " + s.Token},
				// Marks the preset broken when the server is unreachable, which
				// Start checks. Without it the tools just go missing.
				"failOnStartupError": true,
			},
		})
	}
	config := obj{"id": w.ID, "order": order, "plugins": parts}
	if w.Name != "" {
		config["name"] = w.Name
	}
	return patchRow{ID: "preset-" + w.ID, Name: "@deepseek-ai/dsh-agent-preset", Config: config}
}

// plainText keeps dsh from reading {{name}} as a template variable. An unknown
// variable fails every turn of the session.
func plainText(s string) string {
	for strings.Contains(s, "{{") {
		s = strings.ReplaceAll(s, "{{", "{ {")
	}
	return s
}

var (
	whaleID  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	ownTool  = regexp.MustCompile(`^` + ToolPrefix + `[A-Za-z0-9_-]+$`)
	builtins = []string{
		"bash", "read", "read_image", "write", "edit", "apply_patch",
		"glob", "grep", "job_list", "job_output", "job_kill",
		"ask_user_question", "web_search", "web_fetch",
	}
	// inseparable tools come from one dsh part that installs all of them.
	inseparable = [][]string{{"glob", "grep"}, {"job_list", "job_output", "job_kill"}}
)

func (c Config) validate() error {
	for _, f := range []struct{ name, path string }{
		{"DataDir", c.DataDir}, {"RulesDir", c.RulesDir}, {"CredentialsFile", c.CredentialsFile},
	} {
		if !filepath.IsAbs(f.path) {
			return bad(f.name, "must be an absolute path, got %q", f.path)
		}
	}
	if c.Model == "" {
		return bad("Model", "is empty")
	}
	for _, d := range c.WritableDirs {
		if !filepath.IsAbs(d) {
			return bad("WritableDirs", "must hold absolute paths, got %q", d)
		}
	}
	if len(c.Whales) == 0 {
		return bad("Whales", "needs at least one whale")
	}
	seen := map[string]bool{}
	for _, w := range c.Whales {
		if !whaleID.MatchString(w.ID) {
			return bad("Whale.ID", "must be lower-case letters, digits and dashes, got %q", w.ID)
		}
		if seen[w.ID] {
			return bad("Whales", "lists %q twice", w.ID)
		}
		seen[w.ID] = true
		if err := w.validate(c.WritableDirs); err != nil {
			return err
		}
	}
	return nil
}

func (w Whale) validate(writable []string) error {
	field := func(name string) string { return "whale " + w.ID + ": " + name }
	if strings.TrimSpace(w.Persona) == "" {
		return bad(field("Persona"), "is empty")
	}
	switch w.Permission {
	case ReadOnly, WorkspaceWrite, DangerFullAccess:
	default:
		return bad(field("Permission"), "is not a known level: %q", w.Permission)
	}
	if w.Home != "" {
		if !filepath.IsAbs(w.Home) {
			return bad(field("Home"), "must be an absolute path, got %q", w.Home)
		}
		for _, d := range writable {
			if within(w.Home, d) {
				return bad(field("Home"), "is inside the writable directory %q, the whale could rewrite its own briefing", d)
			}
		}
	}
	own := false
	for _, name := range w.Tools {
		if ownTool.MatchString(name) {
			own = true
		} else if !slices.Contains(builtins, name) {
			return bad(field("Tools"), "names a tool mywhale does not support: %q", name)
		}
	}
	for _, set := range inseparable {
		var missing []string
		for _, name := range set {
			if !slices.Contains(w.Tools, name) {
				missing = append(missing, name)
			}
		}
		if len(missing) > 0 && len(missing) < len(set) {
			return bad(field("Tools"), "must hold all or none of %v, missing %v", set, missing)
		}
	}
	if own != (w.ToolServer != nil) {
		return bad(field("ToolServer"), "and tools starting with %s must be set together", ToolPrefix)
	}
	if s := w.ToolServer; s != nil {
		u, err := url.Parse(s.URL)
		if err != nil || u.Scheme != "http" || !loopback(u.Hostname()) {
			return bad(field("ToolServer.URL"), "must be a loopback http address")
		}
		if s.Token == "" {
			return bad(field("ToolServer.Token"), "is empty")
		}
	}
	return nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// within reports whether path is dir or lies below it.
func within(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
}

// WorkDir is the work directory of a whale that has no project of its own. It
// sits below home so that the whale reads its briefing and cannot write to it.
func WorkDir(home string) string { return filepath.Join(home, "work") }

// WriteBriefing stores a whale's standing material in its Home. Open sessions
// see a change on their next step.
func WriteBriefing(home, text string) error {
	if err := os.MkdirAll(WorkDir(home), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(home, rootMarker), nil, 0o600); err != nil {
		return err
	}
	return writeFile(filepath.Join(home, briefingFile), []byte(text))
}

// writeFile replaces path in one step, so dsh never reads half a file.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
