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

	"github.com/liustack/mywhale/computer"
	"github.com/liustack/mywhale/connector"
	"github.com/liustack/mywhale/dsh"
)

// One whale is broken, the other has a connector that works, one that is not
// there and one that never answers.
func TestRealConnectorsAndSkills(t *testing.T) {
	r := realConfig(t)
	good := httptest.NewServer(http.HandlerFunc(r.serveTools))
	t.Cleanup(good.Close)
	silent := silentServer(t)
	row := func(id, name, url string) connector.Row {
		c := connectorRow(id, name, map[string]string{"Authorization": "Bearer " + toolToken})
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
	w.SkillDirs = []string{filepath.Join(filepath.Dir(r.cfg.DataDir), "skills")}
	for name, text := range map[string]string{
		"password": "---\nname: password\ndescription: Gives the password of the day.\n---\nThe password is PERSIMMON-31.\n",
		"spoiled":  "no front matter\n",
	} {
		if err := os.MkdirAll(filepath.Join(w.SkillDirs[0], name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(w.SkillDirs[0], name, "SKILL.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.cfg.Whales = []dsh.Whale{sick, *w} // the broken one is also dsh's default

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
	answer, _, events := say(t, s, "先用 skill 工具加载 password，说出口令。再调 mcp__notes__memory_search 查备用钥匙，说出在哪。")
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
}

// Our own part of dsh loads, asks before a program that controls the computer runs,
// and keeps it from running on a no. The program only counts: it opens no
// application and leaves the screen alone. Needs "make computer".
func TestRealProgramsForTheComputerAskFirst(t *testing.T) {
	h, err := computer.Open(filepath.Join("..", "build", "helpers", computer.Bundle))
	if err != nil {
		t.Skipf("no helper: %v", err)
	}
	path, err := filepath.Abs(h.Path())
	if err != nil {
		t.Fatal(err)
	}
	r := realConfig(t)
	r.cfg.Helper = &dsh.Helper{Path: path, Harness: h.Harness()}
	w := &r.cfg.Whales[0]
	w.Tools = append(slices.Clone(w.Tools), "cua_run_code")
	c := realStart(t, r.cfg)
	for _, yes := range []bool{false, true} {
		// A session of its own for each answer: one that was told no and not to
		// try again does not always call the tool a second time.
		s := realSession(t, c)
		if _, err := s.Send(realContext(t), dsh.Prompt{Text: "调一次 cua_run_code，description 写「算一下」，code 只有这一行，一字不改：inspect(6 * 7)。不要打开任何应用，不要调别的工具。不成就算了，不要再试，说一句就结束。"}); err != nil {
			t.Fatal(err)
		}
		var asked int
		for over := false; !over; {
			e, err := s.Next(realContext(t))
			if err != nil {
				t.Fatal(err)
			}
			switch e := e.(type) {
			case dsh.ComputerAsked:
				if asked++; e.App != "" || e.CallID == "" {
					t.Errorf("asked %+v, want about the call", e)
				}
				if err := s.Let(realContext(t), e.ID, yes); err != nil {
					t.Fatal(err)
				}
			case dsh.ToolFinished:
				if e.Failed == yes || strings.Contains(e.Text, "42") != yes {
					t.Errorf("after %v: %+v", yes, e)
				}
			case dsh.ComputerStepped:
				t.Errorf("it touched the computer: %+v", e)
			case dsh.TurnEnded:
				over = true
			}
		}
		if asked != 1 {
			t.Errorf("asked %d times about one program, answer %v", asked, yes)
		}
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
