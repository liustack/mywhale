package dsh

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/liustack/mywhale/tools/toolname"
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
	// Model is a model id of the deepseek-account channel. A session has it until
	// Session.SetModel.
	Model  string
	Whales []Whale
	// Later are tools of a ToolServer that no whale needs to have now. One that
	// has them can then be added without a restart, see Client.AddWhale.
	Later []string
	// Helper controls the computer for the whales that have "cua_run_code". It
	// must be there when there is such a whale.
	Helper *Helper

	// Command runs dsh. Empty means "dsh" from PATH.
	Command []string
	// Env is the environment dsh starts from. Nil means this process's
	// environment without its DSH_ variables.
	Env []string
	// Launcher replaces the real process in tests, see package dshtest.
	Launcher Launcher
}

// Helper is our build of the program dsh controls the computer with.
type Helper struct {
	// Path is the executable inside its signed application.
	Path string
	// Harness is the version of dsh it was built from. Start refuses any other
	// with a *HelperError.
	Harness string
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
	// Optional, and whales may share one. Sessions see the material only when
	// their work directory is inside Home.
	Home string
	// Tools lists every tool of dsh and of ToolServer the model may see, no more
	// and no less. A whale that is shown anything else stops with a *ToolsError.
	Tools []string
	// Optional are those of Tools the whale can do without, see ToolsChecked.
	Optional []string
	// ToolServer provides the tools named ToolPrefix + name.
	ToolServer *ToolServer
	// Kit provides the tools the model loads when it needs them.
	Kit *Kit
	// Connectors may come and go, ConnectorsChecked tells which are there.
	Connectors []Connector
	// SkillDirs are the folders package skill keeps up to date. They go with the
	// tool "skill". dsh reads changes without a restart, and passes over a skill
	// it cannot read without a word, see Session.Skills. It tells the model where a
	// skill lies, so none of them is in the home of the user.
	SkillDirs  []string
	Permission Permission
}

// ToolServer is our own MCP server on this machine.
type ToolServer struct {
	URL   string
	Token string
}

// Kit is another ToolServer of ours. dsh keeps its tools out of the list the model
// is shown, names them in the system prompt, and adds a tool that loads them.
type Kit struct {
	ToolServer
	// Tools are the names the model sees once they are loaded, prefix included.
	// It has to be all of them: when the model loads one that is left out here,
	// dsh says it did so and never lets it be called.
	Tools []string
}

// loadTool is what a whale with a Kit is always shown of it.
var loadTool = toolname.In(toolname.Kit, toolname.Load)

// Connector is a tool server the user added, which the application stands in
// for. What is behind it is not ours, so it may fail without stopping the whale.
type Connector struct {
	// Name is the serverName in Row.
	Name string
	// Tools are the names the model sees, prefix included.
	Tools []string
	// Row is the row for the preset, as package connector writes it.
	Row json.RawMessage

	startLimit time.Duration
	// onDemand is a connector the model loads the tools of, as those of Kit.
	onDemand bool
}

// loader is what the model is always shown of a connector loaded on demand.
func (c Connector) loader() string { return toolname.In(c.Name, toolname.Load) }

// Connectors turns the rows and tool names of a connector.Set into connectors,
// each with its own tools.
//
// dsh waits for every connector before it comes up, so one that takes the call
// and stays silent delays all whales by its startupTimeoutMs.
func Connectors[R any](rows []R, tools []string) ([]Connector, error) {
	var out []Connector
	for _, r := range rows {
		raw, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		var row struct {
			Config struct {
				ServerName       string
				StartupTimeoutMs int
				ToolLoading      string
			}
		}
		if err := json.Unmarshal(raw, &row); err != nil {
			return nil, err
		}
		if row.Config.StartupTimeoutMs <= 0 {
			return nil, bad("Connectors", "%q has no startupTimeoutMs, dsh might never come up", row.Config.ServerName)
		}
		if l := row.Config.ToolLoading; l != "" && l != "on-demand" {
			return nil, bad("Connectors", "%q loads its tools %q, which mywhale does not know", row.Config.ServerName, l)
		}
		out = append(out, Connector{
			Name: row.Config.ServerName, Row: raw,
			startLimit: time.Duration(row.Config.StartupTimeoutMs) * time.Millisecond,
			onDemand:   row.Config.ToolLoading == "on-demand",
		})
	}
	for _, name := range tools {
		i := slices.IndexFunc(out, func(c Connector) bool { return strings.HasPrefix(name, "mcp__"+c.Name+"__") })
		if i < 0 {
			return nil, bad("Connectors", "have no server for the tool %q", name)
		}
		// dsh would not list it, so it could never be called.
		if out[i].onDemand && name == out[i].loader() {
			return nil, bad("Connectors", "name %q, which dsh adds itself", name)
		}
		out[i].Tools = append(out[i].Tools, name)
	}
	return out, nil
}

// ToolPrefix starts the name of every tool that comes from a ToolServer.
const ToolPrefix = "mcp__" + toolname.Standing + "__"

const rootMarker = ".whale-root"

// ConfigError says which setting is wrong.
type ConfigError struct {
	Field   string
	Problem string
}

func (e *ConfigError) Error() string { return "dsh config: " + e.Field + " " + e.Problem }

func bad(field, format string, args ...any) error {
	return &ConfigError{Field: field, Problem: fmt.Sprintf(format, args...)}
}

// computerRows control the user's screen. They are off unless a whale has
// computerTool, and then only that whale's allow list lets it through.
var computerRows = []string{"ui-cua", "cua-runtime"}

// previewRows show the applications that are operated in the page of dsh. They
// start another program from the folder of the helper, which ours does not have.
var previewRows = []string{"app-cast", "frame-forwarding"}

// computerPart is ours: it asks us before a whale controls the computer. dsh fails
// to start when it cannot load it.
//
//go:embed computer.mjs
var computerPart []byte

const computerPartID = "mywhale-computer"

// Before each step with the user's own mouse and keyboard, the helper waits until
// they have left both alone for handsOff. After handsWait it gives the step up and
// tells the whale. By itself it takes half a second for enough, which is less than
// anybody stops to think while they write.
const (
	handsOff  = 2 * time.Second
	handsWait = 10 * time.Second
)

const (
	computerTool = "cua_run_code"
	computerStep = "cua" // what a call of computerTool calls for each thing it does
	skillTool    = "skill"
)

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
	// Running code outside the sandboxed tools.
	"ptc-runtime", "cordis-host-runner", "terminal-controller",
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
	rows := []patchRow{
		{ID: "credentials", Config: obj{"path": c.CredentialsFile}},
		{ID: "agent-default-model", Config: obj{"provider": Provider, "model": c.Model}},
		{ID: "session-log-deepseek", Config: obj{"enabled": false}},
		{ID: "session-telemetry-otel", Config: obj{"mode": "DISABLED"}},
		// Each session is given its whale's level right after it opens. Until
		// then, and if that ever fails, it can only read. It writes where it works
		// and nowhere else: dsh's one list for the whole process would be open to
		// every whale.
		{ID: "sandbox-policy", Config: obj{"mode": ReadOnly, "additionalWritableRoots": []string{}}},
		// A session that works in a git worktree may write to the .git of its
		// repository, which lies outside. That is where a commit goes.
		{Insert: []patchRow{{ID: "sandbox-policy-git", Name: "@deepseek-ai/dsh-sandbox-policy-git"}}},
		{ID: "agent-preset-registry", Config: obj{"default": c.Whales[0].ID}},
		{ID: "system-prompt", Config: obj{"includeHarnessIdentity": false, "personaPrefix": ""}},
		{ID: "tool-registry-native", Config: obj{"allow": c.allTools()}},
	}
	disabled := disabledRows
	if !c.controls() {
		disabled = slices.Concat(disabled, computerRows)
	} else {
		// dsh asks for each application. Half a minute without an answer is a
		// no to it unless it is told to wait. Without helperPath it takes its own
		// helper. The user's own mouse and keyboard are for a whale to ask for, and
		// dsh asks too. What it does by itself changes with its versions, so each of
		// these is spelled out.
		rows = append(rows, patchRow{ID: "cua-macos", Config: obj{
			"agentPreset": "ptc", "approvalTimeoutMs": false, "helperPath": c.Helper.Path,
			"blockSystemInput": false, "requireSystemInputApproval": true,
			"inputGap": obj{"useSystemInput": obj{
				"quietForMs": handsOff.Milliseconds(), "maxWaitMs": handsWait.Milliseconds(), "events": "all",
			}},
		}}, patchRow{Insert: []patchRow{{ID: computerPartID, Name: c.computerFile()}}})
		disabled = slices.Concat(disabled, previewRows)
	}
	for _, id := range disabled {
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

// controls says whether any whale controls the computer.
func (c Config) controls() bool { return slices.Contains(c.allTools(), computerTool) }

// computerFile is where dsh loads computerPart from.
func (c Config) computerFile() string { return filepath.Join(c.DataDir, computerPartID+".mjs") }

func (c Config) patchFile() string { return filepath.Join(c.DataDir, "mywhale.patch.json") }

// secrets must not show up in errors, which end up on screen and in logs.
func (c Config) secrets() []string {
	var all []string
	for _, w := range c.Whales {
		if w.ToolServer != nil {
			all = append(all, w.ToolServer.Token)
		}
		if w.Kit != nil {
			all = append(all, w.Kit.Token)
		}
	}
	return all
}

func (c Config) allTools() []string {
	all := slices.Clone(c.Later)
	for _, w := range c.Whales {
		all = append(all, w.allTools()...)
	}
	slices.Sort(all)
	return slices.Compact(all)
}

func (w Whale) allTools() []string {
	all := slices.Clone(w.Tools)
	if w.Kit != nil {
		all = append(append(all, loadTool), w.Kit.Tools...)
	}
	for _, c := range w.Connectors {
		if c.onDemand {
			all = append(all, c.loader())
		}
		all = append(all, c.Tools...)
	}
	return all
}

func (w Whale) preset(order int) patchRow {
	has := func(name string) bool { return slices.Contains(w.Tools, name) }
	part := func(id string, config any) patchRow {
		return patchRow{ID: id, Name: "@deepseek-ai/dsh-" + id, Config: config}
	}
	parts := []any{
		// The list for the whole process holds the tools of every whale. This one
		// keeps each to its own.
		part("tool-registry-native", obj{"allow": w.allTools()}),
		part("persona", obj{"prefix": plainText(w.Persona)}),
		// Without the marker dsh climbs to the nearest .git and reads every
		// AGENTS.md on the way.
		part("agent-instructions", obj{
			"maxBytes": 65536, "projectRootMarkers": []string{rootMarker},
			// Not AGENTS.md: a page the whale reads could talk it into writing one
			// in its work directory, and it would be believed from then on.
			"instructionFileCandidates":      []string{briefingFile(w.ID)},
			"localInstructionFileCandidates": []string{},
		}),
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
	if w.ToolServer != nil {
		parts = append(parts, w.ToolServer.row("mywhale-tools", toolname.Standing))
	}
	if w.Kit != nil {
		r := w.Kit.row("mywhale-kit", toolname.Kit)
		r.Config.(obj)["toolLoading"] = "on-demand"
		// One of them may wait for the user. dsh would give it a minute.
		r.Config.(obj)["toolCallTimeoutMs"] = noLimit
		parts = append(parts, r)
	}
	if len(w.SkillDirs) > 0 {
		parts = append(parts,
			// The default folders include one in the work directory. The chat works
			// where the whale can write, so it could give itself skills. A long task
			// in a folder of the user is told what lies there, see engine.TaskText.
			part("skill-filesystem", obj{"includeDefaultRoots": false, "customSkillDirs": w.SkillDirs}),
			part("tool-skill", obj{"catalogDescriptionMaxLength": 1024}))
	}
	for _, c := range w.Connectors {
		parts = append(parts, c.Row)
	}
	config := obj{"id": w.ID, "order": order, "plugins": parts}
	if w.Name != "" {
		config["name"] = w.Name
	}
	return patchRow{ID: "preset-" + w.ID, Name: "@deepseek-ai/dsh-agent-preset", Config: config}
}

// noLimit is about the longest dsh can wait for a call, 24 days.
const noLimit = 2_147_000_000

func (s ToolServer) row(id, name string) patchRow {
	return patchRow{
		ID: id, Name: "@deepseek-ai/dsh-mcp-client",
		Config: obj{
			"serverName": name, "transport": "streamable-http", "url": s.URL,
			"headers": obj{"Authorization": "Bearer " + s.Token},
			// Marks the preset broken when the server is unreachable, which
			// Start checks. Without it the tools just go missing.
			"failOnStartupError": true,
			// dsh comes up only after every server answered. One that takes the
			// call and says nothing would hold up all whales.
			"startupTimeoutMs": 10000,
		},
	}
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
	kitTool  = regexp.MustCompile(`^` + toolname.In(toolname.Kit, "") + `[A-Za-z0-9_-]+$`)
	builtins = []string{
		"bash", "read", "read_image", "write", "edit", "apply_patch",
		"glob", "grep", "job_list", "job_output", "job_kill",
		"ask_user_question", "web_search", "web_fetch", skillTool, computerTool,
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
	if len(c.Whales) == 0 {
		return bad("Whales", "needs at least one whale")
	}
	if c.controls() && (c.Helper == nil || !filepath.IsAbs(c.Helper.Path)) {
		return bad("Helper", "must say where the helper is, a whale controls the computer")
	}
	for _, name := range c.Later {
		if !ownTool.MatchString(name) {
			return bad("Later", "names %q, which is not a tool of ours", name)
		}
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
		if err := w.validate(); err != nil {
			return err
		}
	}
	return nil
}

func (w Whale) validate() error {
	field := func(name string) string { return "whale " + w.ID + ": " + name }
	if strings.TrimSpace(w.Persona) == "" {
		return bad(field("Persona"), "is empty")
	}
	switch w.Permission {
	case ReadOnly, WorkspaceWrite, DangerFullAccess:
	default:
		return bad(field("Permission"), "is not a known level: %q", w.Permission)
	}
	if w.Home != "" && !filepath.IsAbs(w.Home) {
		return bad(field("Home"), "must be an absolute path, got %q", w.Home)
	}
	own := false
	for _, name := range w.Tools {
		if ownTool.MatchString(name) {
			own = true
		} else if !slices.Contains(builtins, name) {
			return bad(field("Tools"), "names a tool mywhale does not support: %q", name)
		}
	}
	for _, name := range w.Optional {
		if !slices.Contains(w.Tools, name) {
			return bad(field("Optional"), "names %q, which is not in Tools", name)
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
	if w.Kit != nil {
		if len(w.Kit.Tools) == 0 {
			return bad(field("Kit.Tools"), "is empty")
		}
		for _, name := range w.Kit.Tools {
			if !kitTool.MatchString(name) || name == loadTool {
				return bad(field("Kit.Tools"), "names %q, which is not a tool to load from %s", name, toolname.Kit)
			}
		}
		if err := w.Kit.validate(field("Kit")); err != nil {
			return err
		}
	}
	if err := w.validateSkills(field("SkillDirs")); err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, c := range w.Connectors {
		if c.Name == "" || toolname.Reserved(c.Name) || seen[c.Name] {
			return bad(field("Connectors"), "use the name %q twice, or a reserved one", c.Name)
		}
		seen[c.Name] = true
		if c.startLimit == 0 {
			return bad(field("Connectors"), "%s was not made by Connectors", c.Name)
		}
	}
	if w.ToolServer != nil {
		return w.ToolServer.validate(field("ToolServer"))
	}
	return nil
}

func (s ToolServer) validate(field string) error {
	u, err := url.Parse(s.URL)
	if err != nil || u.Scheme != "http" || !loopback(u.Hostname()) {
		return bad(field+".URL", "must be a loopback http address")
	}
	if s.Token == "" {
		return bad(field+".Token", "is empty")
	}
	return nil
}

func (w Whale) validateSkills(field string) error {
	if slices.Contains(w.Tools, skillTool) != (len(w.SkillDirs) > 0) {
		return bad(field, "and the tool %q must be set together", skillTool)
	}
	for _, dir := range w.SkillDirs {
		if !filepath.IsAbs(dir) {
			return bad(field, "must hold absolute paths, got %q", dir)
		}
		if w.Home != "" && within(dir, WorkDir(w.Home)) {
			return bad(field, "is inside %q, the whale could rewrite its own skills", WorkDir(w.Home))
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

func briefingFile(whaleID string) string { return whaleID + ".briefing.md" }

// WriteBriefing stores a whale's standing material in its Home. Open sessions
// see a change on their next step.
func WriteBriefing(home, whaleID, text string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(home, rootMarker), nil, 0o600); err != nil {
		return err
	}
	return writeFile(filepath.Join(home, briefingFile(whaleID)), []byte(text))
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
