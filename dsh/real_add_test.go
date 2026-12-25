//go:build dsh

package dsh_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/dsh"
	"github.com/liustack/mywhale/dsh/dshtest"
)

// A whale joins while another is in the middle of an answer. Nothing of the
// other one may notice: not its turn, not its session, and not its connector,
// which dsh would connect to again if it loaded the preset anew.
func TestRealAddWhale(t *testing.T) {
	r := bareConfig(t)
	m := dshtest.NewModel(t)
	r.cfg.CredentialsFile = filepath.Join(t.TempDir(), "credentials.yaml")
	if err := m.Login(r.cfg.CredentialsFile); err != nil {
		t.Fatal(err)
	}
	r.cfg.Launcher = m.Launcher("")
	goOn := make(chan struct{})
	m.Play = func(w *dshtest.Reply, request string) {
		if strings.Contains(request, "take your time") && !strings.Contains(request, "after it") {
			w.Say("half")
			<-goOn
			w.Say(" and half")
		} else {
			w.Say("hello")
		}
		w.End("end_turn")
	}

	var mu sync.Mutex
	hellos := map[string]int{}
	count := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			mu.Lock()
			hellos[name+" "+req.Method]++
			mu.Unlock()
			r.serveTools(w, req)
		})
	}
	seen := func() map[string]int {
		mu.Lock()
		defer mu.Unlock()
		out := map[string]int{}
		for k, v := range hellos {
			out[k] = v
		}
		return out
	}
	serve := func(name string) string {
		s := httptest.NewServer(count(name))
		t.Cleanup(s.Close)
		return s.URL
	}
	notes := func(url string) []dsh.Connector {
		row := connectorRow("1", "notes", map[string]string{"Authorization": "Bearer " + toolToken})
		row.Config.URL = url
		cs, err := dsh.Connectors([]connector.Row{row}, []string{"mcp__notes__memory_search"})
		if err != nil {
			t.Fatal(err)
		}
		return cs
	}
	old := &r.cfg.Whales[0]
	old.Optional = []string{"web_search"} // the made up login has none
	fresh := *old
	fresh.ID, fresh.Name, fresh.Persona, fresh.Home = "xiaobai", "小白", "你是小白。", filepath.Join(filepath.Dir(old.Home), "xiaobai")
	old.Connectors, fresh.Connectors = notes(serve("notes")), notes(serve("fresh notes"))
	old.ToolServer = &dsh.ToolServer{URL: serve("ours") + "/mcp", Token: toolToken}
	if err := dsh.WriteBriefing(fresh.Home, fresh.ID, "你的幸运数字是 11。"); err != nil {
		t.Fatal(err)
	}

	c := realStart(t, r.cfg)
	s := realSession(t, c)
	id, err := s.Send(realContext(t), dsh.Prompt{Text: "take your time"})
	if err != nil {
		t.Fatal(err)
	}
	await(t, s, func(dsh.TextDelta) bool { return true })
	before, pid := seen(), findDSH(t, r.cfg.DataDir)

	begin := time.Now()
	if err := c.AddWhale(realContext(t), fresh); err != nil {
		t.Fatalf("AddWhale: %v", err)
	}
	t.Logf("listed after %v", time.Since(begin))
	if err := c.WhaleErr("xiaobai"); err != nil {
		t.Fatalf("WhaleErr = %v", err)
	}
	n, err := c.NewSession(realContext(t), dsh.SessionOptions{Whale: "xiaobai"})
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	answer, end, events := say(t, n, "hi")
	if end.Outcome != dsh.Completed || answer != "hello" {
		t.Errorf("the new one: %+v, %q", end, answer)
	}
	if got := only[dsh.ConnectorsChecked](events); len(got) != 1 || len(got[0].Missing) != 0 {
		t.Errorf("the connectors of the new one: %+v", got)
	}
	t.Logf("it answered after %v", time.Since(begin))
	last := slices.IndexFunc(m.Sent(), func(q string) bool {
		return strings.Contains(q, "你是小白") && strings.Contains(q, "你的幸运数字是 11")
	})
	if last < 0 {
		t.Error("the new one was not told who it is and what is resident")
	}

	close(goOn)
	if answer, end, _ := until(t, s, id); end.Outcome != dsh.Completed || !strings.HasSuffix(answer, "and half") {
		t.Errorf("the turn under way: %+v, %q", end, answer)
	}
	if answer, end, _ := say(t, s, "after it"); end.Outcome != dsh.Completed || answer != "hello" {
		t.Errorf("the next turn: %+v, %q", end, answer)
	}
	time.Sleep(2 * time.Second)
	t.Logf("calls before %v, after %v", before, seen())
	if now := findDSH(t, r.cfg.DataDir); now != pid {
		t.Errorf("dsh %d became %d", pid, now)
	}
	for _, name := range []string{"ours POST", "notes POST"} {
		if seen()[name] != before[name] {
			t.Errorf("%s: %d calls became %d, the old whale was connected anew", name, before[name], seen()[name])
		}
	}
}
