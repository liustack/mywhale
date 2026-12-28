package engine_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/routine"
	"github.com/liustack/mywhale/task"
	"github.com/liustack/mywhale/tools"
	"github.com/liustack/mywhale/whale"
)

func try(w *enginetest.World, id int64) engine.Trial {
	w.T.Helper()
	x, err := w.TryRoutine(ctx, id)
	w.Must(err)
	return x
}

// tried gives the last trial of a routine once it is over.
func tried(w *enginetest.World, id int64) engine.Trial {
	w.T.Helper()
	w.Sleep(time.Minute)
	x, err := w.LastTrial(ctx, id)
	w.Must(err)
	if x == nil || x.Status == routine.StatusRunning {
		w.T.Fatalf("the trial is %+v", x)
	}
	return *x
}

// stepLines gives what is on a list of a trial, a line each.
func stepLines(all []engine.TrialStep) []string {
	var out []string
	for _, s := range all {
		line := s.Tool[strings.LastIndex(s.Tool, "__")+1:] + " " + string(s.Args)
		if strings.Contains(s.Tool, "__") {
			line = line[1:]
		}
		if s.Asks {
			line = "ask " + line
		}
		out = append(out, line)
	}
	return out
}

// It must never happen that trying a routine out changes a file, calls a tool of a
// connector that may change something, or sends anything, whatever the whale does
// and whatever the user lets it do at work.
func TestATrialChangesNothing(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		other := w.NewWhale("阿白", "")
		c := connect(w, ledger(w.Servers.Up("ledger", "", "look:find", "look:peek", "write", "send")), true)
		w.Must(w.SetConnectorTool(ctx, c.ID, "write", engine.ToolDirect))
		w.Must(w.SetConnectorTool(ctx, c.ID, "peek", engine.ToolAsk))
		permit(w, id, whale.PermissionFull)
		dir := t.TempDir()
		file := filepath.Join(dir, "a.txt")
		w.Must(os.WriteFile(file, []byte("x"), 0o600))
		r := makeRoutine(w, id, daily("早报"))
		memories := func() int {
			all, err := w.Memories(ctx, id, engine.MemoryFilter{})
			w.Must(err)
			return len(all)
		}
		before, told := memories(), len(w.Dsh.Chat(other))

		w.Dsh.PlayLook(id, func(t *enginetest.Turn) {
			if p := t.Permission(); p != whale.PermissionReadOnly {
				w.T.Errorf("it may %s", p)
			}
			for _, call := range []struct {
				tool string
				args map[string]any
			}{
				{"trash_put", map[string]any{"paths": []string{file}}},
				{"memory_write", map[string]any{"kind": "fact", "content": "她喜欢晨跑"}},
				{"whale_ask", map[string]any{"whale_id": other, "message": "查一下票价"}},
				{"present", map[string]any{"paths": []string{file}, "note": "早报"}},
				{"folder_request", map[string]any{"path": dir, "reason": "要写"}},
				{"whale_propose", map[string]any{"name": "跑步", "duty": "跑完全马", "message": "要一头"}},
				{"routine_delete", map[string]any{"id": r.ID}},
				{"task_start", map[string]any{"title": "x", "brief": "x"}},
				{"would_do", map[string]any{"kind": "command", "what": "git push"}},
			} {
				if answer, refused := t.Ours(call.tool, call.args); refused {
					w.T.Logf("%s is refused: %s", call.tool, answer)
				}
			}
			for tool, want := range map[string]string{"find": "find done", "peek": "Not done", "write": "Not done", "send": "Not done"} {
				if answer, failed := t.Theirs("ledger", tool, `{"q":"x"}`); failed || !strings.HasPrefix(answer, want) {
					w.T.Errorf("%s answers %q", tool, answer)
				}
			}
			t.Say("以后每天早上给你一份早报")
		})
		w.Servers.Calls()
		try(w, r.ID)
		x := tried(w, r.ID)

		if got := w.Servers.Calls(); !slices.Equal(got, []string{`ledger find {"q":"x"}`}) {
			t.Errorf("the connector was called with %q", got)
		}
		if _, err := os.Stat(file); err != nil {
			t.Errorf("the file is gone: %v", err)
		}
		if n := memories(); n != before {
			t.Errorf("%d memories, there were %d", n, before)
		}
		if n := len(w.Dsh.Chat(other)); n != told {
			t.Error("the other whale was sent something")
		}
		if asks, err := w.Waiting(ctx); err != nil || len(asks) != 0 {
			t.Errorf("the user is asked %+v, %v", asks, err)
		}
		if all, err := w.Routines(ctx, id); err != nil || len(all) != 1 {
			t.Errorf("routines: %+v, %v", all, err)
		}
		if all, err := w.Tasks(ctx, id); err != nil || len(all) != 0 {
			t.Errorf("tasks: %+v, %v", all, err)
		}
		if x.Status != routine.StatusDone || x.Summary != "以后每天早上给你一份早报" || x.Why != nil {
			t.Errorf("trial %+v", x)
		}
		held := strings.Join(stepLines(x.Held), "\n")
		contains(t, "held", held, "trash_put", "memory_write", "whale_ask", "present", "ask folder_request", "ask whale_propose",
			`would_do {"kind":"command","what":"git push"}`, "ask peek", "\nwrite", "ask send")
		for _, not := range []string{"routine_delete", "task_start", "find"} {
			if strings.Contains(held, not) {
				t.Errorf("%s is on the list:\n%s", not, held)
			}
		}
		if got := stepLines(x.Looked); !slices.Equal(got, []string{`find {"q":"x"}`}) {
			t.Errorf("looked %q", got)
		}
	})
}

// A trial of a whale that asks before every change says so of the Trash as well.
func TestATrialSaysWhetherItWouldAskAboutTheTrash(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		for p, want := range map[engine.Permission]string{whale.PermissionReadOnly: `ask trash_put {"paths":["/a"]}`, whale.PermissionWorkspaceWrite: `trash_put {"paths":["/a"]}`} {
			permit(w, id, p)
			w.Dsh.PlayLook(id, func(t *enginetest.Turn) {
				t.Ours("trash_put", args{"paths": []string{"/a"}})
				t.Say("好")
			})
			try(w, r.ID)
			if got := stepLines(tried(w, r.ID).Held); !slices.Equal(got, []string{want}) {
				t.Errorf("%s: held %q, want %q", p, got, want)
			}
		}
	})
}

// dsh gives a look no tool that writes or runs anything. Should it do so all the
// same, the trial ends there and says so.
func TestATrialEndsWhenItCouldDoMore(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		w.Dsh.PlayLook(id, func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"git push"}`, "ok")
			t.Hang()
		})
		try(w, r.ID)
		if x := tried(w, r.ID); x.Status != routine.StatusFailed || x.Why == nil || x.Why.Kind != engine.NoticeUnapproved || x.Why.Detail != "bash" {
			t.Errorf("trial %+v, %+v", x, x.Why)
		}

		// A request of dsh is not put to the user, and not granted.
		w.Dsh.PlayLook(id, func(t *enginetest.Turn) {
			if t.Do("read", `{"path":"/etc/x"}`, "outside") {
				w.T.Error("it was allowed")
			}
			t.Say("好")
		})
		try(w, r.ID)
		if x := tried(w, r.ID); x.Status != routine.StatusDone || !slices.Equal(stepLines(x.Held), []string{`ask read {"path":"/etc/x"}`}) {
			t.Errorf("trial %+v", x)
		}
		if all := w.Notifications(); len(all) != 0 {
			t.Errorf("the user was told %+v", all)
		}
	})
}

// A step that cannot be put on record is one the user never hears of.
func TestATrialEndsWhenItCannotSayWhatItWouldDo(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		w.Dsh.PlayLook(id, func(t *enginetest.Turn) {
			if _, err := w.DB.Exec(`CREATE TRIGGER full BEFORE INSERT ON routine_trial_steps BEGIN SELECT RAISE(ABORT, 'disk full'); END`); err != nil {
				w.T.Error(err)
			}
			answer, refused := t.Ours("memory_write", map[string]any{"kind": "fact", "content": "x"})
			if !refused || !strings.Contains(answer, "Nothing was done") {
				w.T.Errorf("it reads %q", answer)
			}
			t.Hang()
		})
		try(w, r.ID)
		if x := tried(w, r.ID); x.Status != routine.StatusFailed || x.Why == nil || x.Why.Kind != engine.NoticeFailed {
			t.Errorf("trial %+v, %+v", x, x.Why)
		}
		if len(w.Logged()) == 0 {
			t.Error("nothing is in the log")
		}
	})
}

// A trial counts as no run, and is told of for what it is.
func TestATrialIsNoRunAndNoTask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		starts := len(w.Dsh.Starts())
		spec := daily("早报")
		spec.TokenCap = 5000
		r, err := w.DraftRoutine(ctx, id, spec)
		w.Must(err)
		w.Dsh.PlayLook(id, func(t *enginetest.Turn) {
			t.Spend(100, 20, 120, window)
			t.Use("web_search", `{"query":"早间新闻"}`, "三条")
			t.Use("web_search", `{"query":"早间新闻"}`, "三条")
			t.Use("read", `{"path":"/a/b.md"}`, "x")
			t.Fault(t.Call("read", `{"path":"/gone"}`), "no such file")
			t.Ours("would_do", map[string]any{"kind": "file", "what": "/Users/x/早报.md", "detail": "三条新闻"})
			t.Ours("task_finish", map[string]any{"task_id": 1, "summary": "x", "evidence": []any{}})
			t.Say("会有一份早报")
		})
		events := func() (tasks, routines int) {
			for _, e := range w.Events() {
				switch e.Kind {
				case engine.TaskChanged:
					tasks++
				case engine.RoutinesChanged:
					routines++
				}
			}
			return tasks, routines
		}
		events()
		x := try(w, r.ID)
		if x.Status != routine.StatusRunning || x.RoutineID != r.ID {
			t.Errorf("begun as %+v", x)
		}
		x = tried(w, r.ID)
		if tasks, routines := events(); tasks != 0 || routines == 0 {
			t.Errorf("told of %d times as a task, %d as a routine", tasks, routines)
		}
		if n := len(w.Dsh.Starts()); n != starts {
			t.Error("dsh was started again for it")
		}
		if x.Tokens != 120 || x.Would != 1 || x.Changed {
			t.Errorf("trial %+v", x)
		}
		if got := stepLines(x.Looked); !slices.Equal(got, []string{`web_search {"query":"早间新闻"}`, `read {"path":"/a/b.md"}`}) {
			t.Errorf("looked %q", got)
		}
		// Where the whale may not write the user would have been asked.
		if got := stepLines(x.Held); len(got) != 1 || !strings.HasPrefix(got[0], "ask would_do") {
			t.Errorf("held %q", got)
		}
		if n := len(runs(w, r.ID)); n != 0 {
			t.Errorf("%d runs", n)
		}
		all, err := w.Routines(ctx, id)
		w.Must(err)
		if all[0].Last != nil || !all[0].Paused {
			t.Errorf("routine %+v", all[0])
		}
		contains(t, "conversation", chat(w, id), "trial done: 早报, would do 1")
		if strings.Contains(chat(w, id), "task ") {
			t.Errorf("it shows as a task:\n%s", chat(w, id))
		}
		text := w.Dsh.Looks(id)[0].Text
		contains(t, "what it is told", text, "trial run", "写早报", "would_do")
		if strings.Contains(text, "task_finish") {
			t.Errorf("it is told how a task goes:\n%s", text)
		}
		today, err := w.SpentToday(ctx)
		w.Must(err)
		if len(today.On) != 1 || today.On[0].What != engine.SpentTrial || today.On[0].Name != "早报" || today.Used != 120 {
			t.Errorf("spent %+v", today)
		}
		if found, err := w.Search(ctx, engine.SearchQuery{Text: "一份早报", Limit: 9}); err != nil || len(found) != 0 {
			t.Errorf("what it would do is found: %+v, %v", found, err)
		}
		// The whale does not hear of it, and does not have it among its tasks.
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			if answer, _ := t.Ours("task_list", nil); strings.Contains(answer, "早报") {
				w.T.Errorf("its tasks are %q", answer)
			}
		})
		w.Say(id, "你好")
		if told := w.Dsh.Chat(id)[0].Text; strings.Contains(told, "早报") {
			t.Errorf("it is told %q", told)
		}
		spec.Prompt = "换个写法"
		_, err = w.UpdateRoutine(ctx, r.ID, spec)
		w.Must(err)
		if x := tried(w, r.ID); !x.Changed {
			t.Error("the trial still counts after the routine was changed")
		}
	})
}

func TestATrialKeepsToTheLimits(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		spec := daily("早报")
		spec.TokenCap = 1000
		r := makeRoutine(w, id, spec)
		w.Dsh.PlayLook(id, func(t *enginetest.Turn) { t.Spend(1000, 1, 1001, window); t.Hang() })
		try(w, r.ID)
		x := tried(w, r.ID)
		if x.Status != routine.StatusOverCap || x.Why == nil || x.Why.Over == nil || x.Why.Over.Limit != engine.LimitRun || x.Why.Over.Cap != 1000 {
			t.Errorf("trial %+v, %+v", x, x.Why)
		}
		if all, err := w.Routines(ctx, id); err != nil || all[0].Paused {
			t.Errorf("it counts as a failure of the routine: %+v, %v", all, err)
		}
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1000}))
		if _, err := w.TryRoutine(ctx, r.ID); !errors.Is(err, engine.ErrOverLimit) {
			t.Errorf("with nothing left today: %v", err)
		}
	})
}

func TestStoppingATrial(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小鲸", "")
		id := w.NewWhale("小蓝", "")
		r := makeRoutine(w, id, daily("早报"))
		hang := func(t *enginetest.Turn) { t.Say("在看"); t.Hang() }
		w.Dsh.PlayLook(id, hang, hang, hang, hang)
		x := try(w, r.ID)
		w.Sleep(10 * time.Second)
		if _, err := w.TryRoutine(ctx, r.ID); !errors.Is(err, routine.ErrTrialActive) {
			t.Errorf("a second one: %v", err)
		}
		if b, err := w.Busy(ctx); err != nil || len(b.Reasons) != 1 || b.Reasons[0].What != engine.BusyTrial {
			t.Errorf("busy with %+v, %v", b, err)
		}
		// The chat goes on beside it.
		w.Say(id, "在吗")
		contains(t, "conversation", chat(w, id), "trial running: 早报", "whale done: ok")
		w.Must(w.StopTrial(ctx, x.ID))
		if x := tried(w, r.ID); x.Status != routine.StatusInterrupted || x.Why == nil || x.Why.Kind != engine.NoticeStopped || x.Summary != "" {
			t.Errorf("trial %+v, %+v", x, x.Why)
		}
		w.Must(w.StopTrial(ctx, x.ID)) // it is over

		// Killed comes last: it goes on from a copy of the database.
		for _, cut := range []struct {
			how string
			do  func()
		}{{"quit", w.Restart}, {"without dsh", func() { w.Dsh.Crash() }}, {"killed", w.Kill}} {
			how := cut.how
			y := try(w, r.ID)
			w.Sleep(10 * time.Second)
			cut.do()
			w.Sleep(time.Minute)
			w.Logged()
			if got := tried(w, r.ID); got.ID != y.ID || got.Status != routine.StatusInterrupted || got.Why == nil {
				t.Errorf("%s: %+v, begun as %+v", how, got, y)
			}
			if strings.Contains(chat(w, id), "trial running") {
				t.Errorf("%s: the chat says that it goes on:\n%s", how, chat(w, id))
			}
			if n := len(w.Dsh.Open()); n > 1 {
				t.Errorf("%s: %d sessions are open", how, n)
			}
			w.Dsh.PlayLook(id, hang)
		}
		if all, err := w.Tasks(ctx, id, task.Interrupted, task.Running); err != nil || len(all) != 0 {
			t.Errorf("left are %+v, %v", all, err)
		}

		// Deleted with its routine, it leaves a line that says that it is over.
		try(w, r.ID)
		w.Sleep(10 * time.Second)
		w.Must(w.DeleteRoutine(ctx, r.ID))
		w.Sleep(time.Minute)
		if strings.Contains(chat(w, id), "trial running") {
			t.Errorf("the chat says that it goes on:\n%s", chat(w, id))
		}

		// So is one with its whale.
		r = makeRoutine(w, id, daily("早报"))
		w.Dsh.PlayLook(id, hang)
		try(w, r.ID)
		w.Sleep(10 * time.Second)
		w.Must(w.DeleteWhale(ctx, id))
		w.Sleep(time.Minute)
		if n := len(w.Dsh.Open()); n > 1 {
			t.Errorf("%d sessions are open", n)
		}
	})
}

// A look belongs to the whale and not to it at work: what goes wrong in one says
// nothing about the other, and the calls of the two are told apart.
func TestALookBesideTheWhaleAtWork(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		ledgerOf(w)
		r := makeRoutine(w, id, daily("早报"))
		same := func(answers *[]string) enginetest.Scene {
			return func(t *enginetest.Turn) {
				t.Pause(5 * time.Second)
				answer, _ := t.Ours("memory_write", map[string]any{"kind": "fact", "content": "她喜欢晨跑"})
				*answers = append(*answers, answer)
				answer, _ = t.Theirs("ledger", "write", entry)
				*answers = append(*answers, answer)
			}
		}
		var looked, worked []string
		w.Dsh.PlayLook(id, same(&looked))
		w.Dsh.PlayTask(id, same(&worked))
		try(w, r.ID)
		_, err := w.RunRoutine(ctx, r.ID)
		w.Must(err)
		w.Sleep(20 * time.Second)
		called(t, w, "before any answer")
		w.Must(w.Approve(ctx, w.Waits().ID))
		called(t, w, "after the yes", written)
		if len(looked) != 2 || !strings.HasPrefix(looked[0], tools.NotDone) || !strings.HasPrefix(looked[1], "Not done") {
			t.Errorf("the look reads %q", looked)
		}
		if len(worked) != 2 || strings.Contains(fmt.Sprint(worked), "Not done") {
			t.Errorf("the whale at work reads %q", worked)
		}
	})
}
