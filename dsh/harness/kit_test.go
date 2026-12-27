package harness_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
)

// notes keeps the last configuration dsh was given.
type notes struct {
	dsh.Launcher
	patch []byte
}

func (n *notes) Configure(file string, patch []byte) error {
	n.patch = patch
	return n.Launcher.Configure(file, patch)
}

// carrying is a client with the token of a whale.
type carrying string

func (c carrying) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(c))
	return http.DefaultTransport.RoundTrip(r)
}

// served asks the server itself what it has at an address.
func served(t *testing.T, url, token string) []string {
	t.Helper()
	s, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(),
		&mcp.StreamableClientTransport{Endpoint: url, HTTPClient: &http.Client{Transport: carrying(token)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	list, err := s.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tool := range list.Tools {
		out = append(out, tool.Name)
	}
	return out
}

// dsh says that it has loaded a tool also when the tool is not in the allow list,
// and then the model never gets to call it. So every tool that is served has to be
// in both lists, and so has what loads them.
func TestEveryToolThatIsServedIsAllowed(t *testing.T) {
	server := tools.New(tools.Config{Backend: struct{ tools.Backend }{}})
	hs := httptest.NewServer(server)
	defer hs.Close()
	token := server.Grant(1)

	srv := dshtest.New(t)
	kept := &notes{Launcher: srv}
	f := deaf(t, srv, "whale-1")
	f.h = harness.New(harness.Config{Dir: t.TempDir(), CredentialsFile: "/login.yaml", Model: "deepseek-flash", Launcher: kept})
	t.Cleanup(func() { f.h.Close(context.Background()) })
	p := &f.setup.Presets[0]
	p.ToolsURL, p.KitURL, p.ToolsToken = hs.URL+"/mcp", tools.KitURL(hs.URL+"/mcp"), token
	f.ear = listen(t, f.h)
	f.start()

	type row struct {
		ID     string
		Config struct {
			Allow, Plugins json.RawMessage
			ServerName     string
			ToolLoading    string
			URL            string
		}
		Insert []row
	}
	var rows, parts []row
	if err := json.Unmarshal(kept.patch, &rows); err != nil {
		t.Fatal(err)
	}
	preset := rows[slices.IndexFunc(rows, func(r row) bool { return len(r.Insert) > 0 && strings.HasPrefix(r.Insert[0].ID, "preset-") })].Insert[0]
	if err := json.Unmarshal(preset.Config.Plugins, &parts); err != nil {
		// The group for compaction has a list for its configuration.
		var raw []json.RawMessage
		if err := json.Unmarshal(preset.Config.Plugins, &raw); err != nil {
			t.Fatal(err)
		}
		parts = nil
		for _, r := range raw {
			var part row
			if json.Unmarshal(r, &part) == nil {
				parts = append(parts, part)
			}
		}
	}
	find := func(all []row, id string) row {
		t.Helper()
		i := slices.IndexFunc(all, func(r row) bool { return r.ID == id })
		if i < 0 {
			t.Fatalf("dsh is given no %s", id)
		}
		return all[i]
	}
	kit := find(parts, "mywhale-kit").Config
	if kit.ServerName != toolname.Kit || kit.ToolLoading != "on-demand" {
		t.Errorf("the kit is %q, loaded %q", kit.ServerName, kit.ToolLoading)
	}
	want := []string{toolname.In(toolname.Kit, toolname.Load)}
	for _, name := range served(t, kit.URL, token) {
		want = append(want, toolname.In(toolname.Kit, name))
	}
	for _, name := range served(t, find(parts, "mywhale-tools").Config.URL, token) {
		want = append(want, toolname.In(toolname.Standing, name))
	}
	for where, all := range map[string][]row{"dsh as a whole": rows, "the whale": parts} {
		var allow []string
		if err := json.Unmarshal(find(all, "tool-registry-native").Config.Allow, &allow); err != nil {
			t.Fatal(err)
		}
		for _, name := range want {
			if !slices.Contains(allow, name) {
				t.Errorf("%s may not use %s, which is served", where, name)
			}
		}
	}
	if len(want) < 10 {
		t.Errorf("served are only %v", want)
	}
}

// The whale is shown what loads the kit, and after that each tool it asked for.
func TestAWhaleLoadsATool(t *testing.T) {
	srv := dshtest.New(t)
	f := up(t, srv, "whale-1")
	id := f.session("whale-1")
	shown := map[string]bool{}
	srv.OnPrompt(func(turn *dshtest.Turn) {
		for _, name := range tools.Names(tools.OnDemand) {
			turn.Load(name)
			shown[name] = slices.Contains(turn.Shown(), toolname.In(toolname.Kit, name))
		}
	})
	f.send(id, "message-1", engine.Queue)
	if end, _ := until[engine.TurnEnded](f.ear); end.End != engine.EndCompleted {
		t.Fatalf("end = %+v", end)
	}
	for name, ok := range shown {
		if !ok {
			t.Errorf("%s was loaded and is not there", name)
		}
	}
}
