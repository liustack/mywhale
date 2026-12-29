//go:build dsh

package harness_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/dsh/harness"
	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/tools/toolname"
)

// shown is what one request to the model carried besides the messages.
type shown struct {
	system string
	tools  []string
	size   int // of the system prompt and the tools, in bytes as sent
}

// shownIn reads the requests dsh made, the first of each kind of session: the
// chat, and the long task whose brief holds mark.
func shownIn(t *testing.T, sent []string, mark string) (chat, task shown) {
	t.Helper()
	found := 0
	for _, s := range sent {
		parts := strings.SplitN(s, "\n", 3)
		if len(parts) < 3 {
			continue
		}
		body := parts[2]
		var r struct {
			System   json.RawMessage
			Tools    []json.RawMessage
			Messages []struct{ Content json.RawMessage }
		}
		if json.Unmarshal([]byte(body), &r) != nil || len(r.Messages) == 0 {
			continue
		}
		var x shown
		var system any
		if json.Unmarshal(r.System, &system) == nil {
			b, _ := json.Marshal(system)
			x.system = string(b)
		}
		x.size = len(r.System)
		for _, raw := range r.Tools {
			var tool struct{ Name string }
			if json.Unmarshal(raw, &tool) == nil {
				x.tools = append(x.tools, tool.Name)
			}
			x.size += len(raw)
		}
		first := string(r.Messages[0].Content)
		switch {
		case strings.Contains(first, mark) && task.system == "":
			task, found = x, found+1
		case !strings.Contains(first, mark) && !strings.Contains(first, "housekeeping") && chat.system == "":
			chat, found = x, found+1
		}
		if found == 2 {
			return chat, task
		}
	}
	t.Fatalf("dsh was not seen asking for both the chat and the task, %d requests", len(sent))
	return chat, task
}

// A long task is shown its own rules and tools, and the chat its own: neither
// carries the other's. Played, so it costs nothing, and the sizes are logged for
// comparison.
func TestRealEachSessionIsShownItsOwnTools(t *testing.T) {
	cfg, root := bare(t)
	const brief = "把名单里重复的名字去掉，存成新文件"
	acted, model := played(t, cfg,
		line{hears: "派个长活", tool: "mcp__mywhale__task_start", args: `{"title":"整理名单","brief":"` + brief + `"}`, says: "派出去了。"},
		line{hears: brief, tool: "mcp__mywhale__task_finish", args: `{"task_id":1,"summary":"好了"}`, says: "收工。"},
	)
	p := newPod(t, 3*time.Minute, harness.New(acted), root)
	id := p.whale("小鲸")
	p.answer(p.say(id, "派个长活：把名单里重复的名字去掉。"))
	p.ended(id, 0)
	chat, task := shownIn(t, model.Sent(), brief)
	t.Logf("chat: %d bytes of system prompt and tools, %d tools", chat.size, len(chat.tools))
	t.Logf("task: %d bytes of system prompt and tools, %d tools", task.size, len(task.tools))
	has := func(what string, s shown, want bool, names ...string) {
		t.Helper()
		for _, n := range names {
			if slices.Contains(s.tools, "mcp__mywhale__"+n) != want {
				t.Errorf("%s: %s shown is %v", what, n, !want)
			}
		}
	}
	has("chat", chat, true, "task_start", "task_continue", "whale_take_on", "memory_write", "whale_ask")
	has("chat", chat, false, "task_finish", "task_progress")
	has("task", task, true, "task_finish", "task_progress", "present", "memory_search", "whale_ask")
	has("task", task, false, "task_start", "task_continue", "whale_take_on", "memory_write", "memory_update", "routine_delete", "routine_run_now")
	for _, x := range []string{"You are the main whale", "anything new comes to you first", "whale_take_on", "goal_reached", "routine_propose"} {
		if strings.Contains(task.system, x) {
			t.Errorf("the task is told %q", x)
		}
	}
	if !strings.Contains(chat.system, "You are the main whale") {
		t.Error("the main whale is not told that it is")
	}
}

// A long task of the main whale works with the tools of a task alone: it does the
// job, hands it in with what proves it, and does nothing the chat is for.
func TestRealTaskWorksWithItsOwnTools(t *testing.T) {
	const n = 3
	s := score{t: t}
	for i := range n {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			p := realPod(t, 8*time.Minute)
			w, err := p.CreateWhale(p.ctx, engine.NewWhale{Name: "小鲸"})
			p.must(err)
			d := p.through(p.say(w.ID, "放后台做：写一份三行的读书会通知，周六下午三点，地点在青禾书店二楼，存成 通知.md。写完告诉我。"))
			var wrong []string
			all, err := p.Tasks(p.ctx, w.ID)
			p.must(err)
			if len(all) != 1 {
				t.Fatalf("%d long tasks", len(all))
			}
			// Whether the app could check a command it was shown is another
			// matter, see TestRealTaskGoesByTheWay: done is enough here.
			k := p.over(all[0].ID)
			t.Logf("the task ended as %s", k.Phase)
			if k.Phase != engine.TaskVerified && k.Phase != engine.TaskClaimed {
				wrong = append(wrong, "the task ended as "+string(k.Phase))
			}
			if !slices.ContainsFunc(k.Evidence, func(e engine.TaskEvidence) bool {
				text, err := os.ReadFile(e.Path)
				return err == nil && filepath.Base(e.Path) == "通知.md" && strings.Contains(string(text), "青禾书店")
			}) {
				wrong = append(wrong, fmt.Sprintf("handed in %+v", k.Evidence))
			}
			for _, m := range d.tasks {
				if m.Tool == nil {
					continue
				}
				if name, ours := toolname.Ours(m.Tool.Tool); ours && !slices.Contains(tools.For(tools.ForTask, tools.Standing), name) && !slices.Contains(tools.For(tools.ForTask, tools.OnDemand), name) {
					wrong = append(wrong, "the task called "+name)
				}
				if m.Tool.Failed && strings.Contains(m.Tool.Output, "not found") {
					wrong = append(wrong, "the task reached for "+m.Tool.Tool)
				}
			}
			if cards := d.asks(); len(cards) != 0 {
				wrong = append(wrong, fmt.Sprintf("%d cards", len(cards)))
			}
			s.judge(fmt.Sprint(i), wrong...)
		})
	}
	s.need("tasks that keep to their tools", n)
}
