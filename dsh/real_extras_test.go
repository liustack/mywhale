//go:build dsh

package dsh_test

import (
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/dsh"
)

// One whale is broken, the other has a connector that works, one that is not
// there and one that never answers.
func TestRealConnectorsSkillsAndFork(t *testing.T) {
	r := realConfig(t)
	good := httptest.NewServer(http.HandlerFunc(r.serveTools))
	t.Cleanup(good.Close)
	silent := silentServer(t)
	row := func(id, name, url string) connector.Row {
		c := connectorRow(id, name, map[string]string{"Authorization": "Bearer ${credential:MYWHALE_SECRET_1}"})
		c.Config.URL = url
		return c
	}
	cs, err := dsh.Connectors([]connector.Row{
		row("1", "notes", good.URL), row("2", "dead", "http://127.0.0.1:9/mcp"), row("3", "silent", silent),
	}, []string{"mcp__notes__memory_search", "mcp__dead__x", "mcp__silent__x"})
	if err != nil {
		t.Fatal(err)
	}
	w := &r.cfg.Whales[0]
	sick := *w
	sick.ID, sick.Home, sick.ToolServer = "sick", "", &dsh.ToolServer{URL: w.ToolServer.URL, Token: "wrong-token"}
	w.Connectors, w.Tools = cs, append(slices.Clone(w.Tools), "skill")
	w.SkillDir = filepath.Join(filepath.Dir(r.cfg.DataDir), "skills")
	for name, text := range map[string]string{
		"password": "---\nname: password\ndescription: Gives the password of the day.\n---\nThe password is PERSIMMON-31.\n",
		"spoiled":  "no front matter\n",
	} {
		if err := os.MkdirAll(filepath.Join(w.SkillDir, name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.SkillDir, name, "SKILL.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.cfg.Whales = []dsh.Whale{sick, *w} // the broken one is also dsh's default
	r.cfg.Secrets = []string{"MYWHALE_SECRET_1=" + toolToken}

	begin := time.Now()
	c := realStart(t, r.cfg)
	t.Logf("started in %v", time.Since(begin))
	var preset *dsh.PresetError
	if err := c.WhaleErr("sick"); !errors.As(err, &preset) || strings.Contains(err.Error(), "wrong-token") {
		t.Errorf("WhaleErr = %v, want a *PresetError without the token", err)
	}
	begin = time.Now()
	s := realSession(t, c)
	t.Logf("session in %v", time.Since(begin))
	if got, err := s.Skills(realContext(t)); err != nil || !slices.Equal(got, []string{"password"}) {
		t.Errorf("Skills = %v, %v, want the one that is not spoiled", got, err)
	}
	answer, first, events := say(t, s, "先用 skill 工具加载 password，说出口令。再调 mcp__notes__memory_search 查备用钥匙，说出在哪。")
	if !strings.Contains(answer, "PERSIMMON-31") || !strings.Contains(answer, "花盆") {
		t.Errorf("answer = %q", answer)
	}
	checks := only[dsh.ConnectorsChecked](events)
	if len(checks) != 1 {
		t.Fatalf("checks = %+v, want one", checks)
	}
	var missing []string
	for _, m := range checks[0].Missing {
		missing = append(missing, m.Name)
	}
	if !slices.Equal(missing, []string{"dead", "silent"}) {
		t.Errorf("missing = %v", missing)
	}

	say(t, s, "不用工具，记住暗号 KIWI-5，只回好。")
	f, err := c.Fork(realContext(t), s.ID(), first.Seq)
	if err != nil {
		t.Fatalf("Fork: %v", err)
	}
	answer, _, events = say(t, f, "不用工具。口令是什么？你知道 KIWI 开头的暗号吗，不知道就说不知道。")
	if !strings.Contains(answer, "PERSIMMON-31") || strings.Contains(answer, "KIWI-5") {
		t.Errorf("the fork says %q", answer)
	}
	if got := only[dsh.ConnectorsChecked](events); len(got) != 1 || len(got[0].Missing) != 2 {
		t.Errorf("checks in the fork = %+v", got)
	}
}

// silentServer takes connections and never says a word.
func silentServer(t *testing.T) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		var open []net.Conn // a forgotten connection gets closed
		for {
			c, err := l.Accept()
			if err != nil {
				for _, c := range open {
					c.Close()
				}
				return
			}
			open = append(open, c)
		}
	}()
	return "http://" + l.Addr().String() + "/mcp"
}
