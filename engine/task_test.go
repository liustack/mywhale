package engine_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/liustack/mywhale/engine"
	"github.com/liustack/mywhale/engine/enginetest"
	"github.com/liustack/mywhale/memory"
	"github.com/liustack/mywhale/task"
)

type evidence = map[string]any

func phase(t *testing.T, w *enginetest.World, id int64, want engine.Phase) engine.Task {
	t.Helper()
	k := w.TaskNow(id)
	if k.Phase != want {
		t.Errorf("the task is %s, want %s", k.Phase, want)
	}
	return k
}

// chat gives the conversation as one text.
func chat(w *enginetest.World, id int64) string { return strings.Join(w.Lines(id), "\n") }

func write(t *enginetest.Turn, name, content string) string {
	path := filepath.Join(t.Dir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		panic(err)
	}
	return path
}

func long(t *enginetest.Turn) { t.Say("在干"); t.Hang() }

func TestALongTaskRunsBesideTheChat(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "整理发票", func(t *enginetest.Turn) {
			t.Say("先看看")
			t.Ours("task_progress", args{"task_id": t.Task(), "note": "在读第一批"})
			t.Pause(time.Hour)
			t.Done("都归好了", evidence{"kind": "file", "path": write(t, "a.txt", "x")})
		})
		k = phase(t, w, k.ID, engine.TaskRunning)
		if k.Note != "在读第一批" || k.TokenLimit != 5_000_000 || k.WorkDir != filepath.Join(w.Dir, "whales", "1", "tasks", "1") {
			t.Errorf("the task is %+v", k)
		}
		state(t, w, id, engine.Working)
		w.Say(id, "今天星期几")
		contains(t, "the chat goes on", chat(w, id), "task running: 整理发票", "user sent: 今天星期几\nwhale done: ok")
		w.Sleep(2 * time.Hour)
		k = phase(t, w, k.ID, engine.TaskVerified)
		if len(k.Evidence) != 1 || !k.Evidence[0].Verified {
			t.Errorf("evidence: %+v", k.Evidence)
		}
		contains(t, "conversation", chat(w, id), "task outcome verified: 都归好了")
		contains(t, "what the task did", strings.Join(w.TaskLines(k.ID), "\n"), "whale done: 先看看", "task_finish")
		lacks(t, "the chat", chat(w, id), "先看看")

		// The whale hears of it with the next message, once.
		w.Say(id, "怎么样了")
		w.Say(id, "好")
		told := w.Dsh.Chat(id)
		contains(t, "the next message", told[2].Text, "long task #1", "都归好了", "done and checked")
		lacks(t, "the one after", told[3].Text, "都归好了")
	})
}

func TestTheInterfaceHearsOfEveryStage(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Events()
		k := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Do("bash", rm, ""); t.Done("好了") })
		w.Must(w.Approve(ctx, w.Waits().ID))
		var stages []string
		for _, e := range w.Events() {
			switch {
			case e.Kind == engine.TaskChanged:
				if e.TaskID != k.ID || e.Task == nil {
					t.Fatalf("event %+v", e)
				}
				stages = append(stages, string(e.Task.Phase))
			case e.Message != nil && (e.TaskID != 0) != (e.Message.CardID != 0):
				t.Errorf("event about task %d with a message under card %d", e.TaskID, e.Message.CardID)
			}
		}
		if got := strings.Join(slices.Compact(stages), " "); got != "running awaiting_approval running claimed" {
			t.Errorf("stages: %s", got)
		}
	})
}

func TestTheBriefStandsAlone(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "整理发票", long)
		p := w.Dsh.TaskChat(id)
		if len(p) != 1 {
			t.Fatalf("%d messages", len(p))
		}
		contains(t, "what the task is told", p[0].Text, "long task #1", "把整理发票这件事做完", "task_finish", filepath.Join("tasks", "1"))
	})
}

// It must never happen that work shows as checked when it was not.
func TestDoneIsOnlyCheckedWhenTheEvidenceHolds(t *testing.T) {
	good := func(t *enginetest.Turn) evidence {
		return evidence{"kind": "file", "path": write(t, "a.txt", "x")}
	}
	for name, c := range map[string]struct {
		give func(t *enginetest.Turn) []evidence
		want engine.Phase
	}{
		"no evidence":        {func(t *enginetest.Turn) []evidence { return nil }, engine.TaskClaimed},
		"only a link":        {func(t *enginetest.Turn) []evidence { return []evidence{{"kind": "link", "url": "https://a.b"}} }, engine.TaskClaimed},
		"a file":             {func(t *enginetest.Turn) []evidence { return []evidence{good(t)} }, engine.TaskVerified},
		"a file that is not": {func(t *enginetest.Turn) []evidence { return []evidence{good(t), {"kind": "file", "path": "/no/such"}} }, engine.TaskClaimed},
		"a file from before": {func(t *enginetest.Turn) []evidence {
			old := write(t, "old.txt", "x")
			if err := os.Chtimes(old, time.Time{}, time.Now().Add(-time.Hour)); err != nil {
				panic(err)
			}
			return []evidence{good(t), {"kind": "file", "path": old}}
		}, engine.TaskClaimed},
		"a command that ran":    {ran(`go test`, "ok 12 tests", "go   test", "12 tests"), engine.TaskVerified},
		"another command":       {ran(`go vet`, "ok 12 tests", "go test", "12 tests"), engine.TaskClaimed},
		"output it did not say": {ran(`go test`, "FAIL", "go test", "ok"), engine.TaskClaimed},
		// Of our own commands the page or file is the proof, not that they ran: behind a
		// pipe they have always succeeded.
		"our own command":                {ours(`mywhale page build a.html b.html`), engine.TaskClaimed},
		"our own, behind a pipe":         {ours(`mywhale page build a.html b.html | tail -3`), engine.TaskClaimed},
		"our own, before another":        {ours(`mywhale page build a.html b.html; true`), engine.TaskClaimed},
		"our own, after another":         {ours(`cd work && mywhale page build a.html b.html || true`), engine.TaskClaimed},
		"our own, in a shell of its own": {ours(`(mywhale guide)`), engine.TaskClaimed},
		"our own, in a string":           {ours(`bash -c 'mywhale page build a.html b.html | cat'`), engine.TaskClaimed},
		"our own, in another command":    {ours(`echo $(mywhale --version)`), engine.TaskClaimed},
		"our own, by its path":           {ours(`/Applications/mywhale.app/Contents/Helpers/mywhale guide`), engine.TaskClaimed},
		"our own, in a variable":         {ours(`M=mywhale; $M guide`), engine.TaskClaimed},
		"our own, over several lines":    {ours("set -e\nmywhale guide\necho ok"), engine.TaskClaimed},
		"a command in our folder":        {ours(`python3 /Users/Shared/mywhale/ab12/whales/1/check.py mywhale.db`), engine.TaskVerified},
		"our own, with a file that is good": {func(t *enginetest.Turn) []evidence {
			return append(ours(`mywhale page build a.html b.html`)(t), good(t))
		}, engine.TaskVerified},
		"our own that went wrong, with a file that is good": {func(t *enginetest.Turn) []evidence {
			t.ReturnUnproven(t.Call("bash", `{"command":"mywhale page build a.html b.html"}`), "Not built\n[exit code: 10]")
			return []evidence{{"kind": "command", "command": "mywhale page build a.html b.html", "output": "Not built"}, good(t)}
		}, engine.TaskClaimed},
		"a command that exited with an error":      {unproven("ok pkg/a\nFAIL pkg/b\n[exit code: 1]"), engine.TaskClaimed},
		"a command that was killed":                {unproven("ok pkg/a\n[killed by signal: SIGTERM]"), engine.TaskClaimed},
		"a command that runs on in the background": {unproven("ok pkg/a\n[still running after 60000ms; moved to background job bash-1]"), engine.TaskClaimed},
	} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				k := w.StartTask(id, "测试", func(t *enginetest.Turn) { t.Done("好了", c.give(t)...) })
				phase(t, w, k.ID, c.want)
				if c.want == engine.TaskClaimed {
					contains(t, "conversation", chat(w, id), "task outcome claimed")
					lacks(t, "conversation", chat(w, id), "已核对")
				}
			})
		})
	}
}

func ran(command, output, claimed, excerpt string) func(t *enginetest.Turn) []evidence {
	return func(t *enginetest.Turn) []evidence {
		t.Use("bash", `{"command":"`+command+`"}`, output)
		return []evidence{{"kind": "command", "command": claimed, "output": excerpt}}
	}
}

// ours is for a command that ran, succeeded and printed what is claimed.
func ours(command string) func(t *enginetest.Turn) []evidence {
	return func(t *enginetest.Turn) []evidence {
		args, err := json.Marshal(evidence{"command": command})
		if err != nil {
			panic(err)
		}
		t.Use("bash", string(args), "Built b.html")
		return []evidence{{"kind": "command", "command": command, "output": "Built b.html"}}
	}
}

// unproven is for a command that printed what is claimed and did not succeed.
func unproven(output string) func(t *enginetest.Turn) []evidence {
	return func(t *enginetest.Turn) []evidence {
		t.ReturnUnproven(t.Call("bash", `{"command":"go test"}`), output)
		return []evidence{{"kind": "command", "command": "go test", "output": "ok pkg/a"}}
	}
}

func TestACommandOfTheChatProvesNothingForATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(t *enginetest.Turn) { t.Use("bash", `{"command":"go test"}`, "ok") })
		w.Say(id, "测一下")
		k := w.StartTask(id, "再测", func(t *enginetest.Turn) {
			t.Done("好了", evidence{"kind": "command", "command": "go test", "output": "ok"})
		})
		phase(t, w, k.ID, engine.TaskClaimed)
	})
}

func TestATaskThatForgetsToCloseIsRemindedOnce(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "写稿", func(t *enginetest.Turn) { t.Say("写完了") }, func(t *enginetest.Turn) { t.Say("真写完了") })
		phase(t, w, k.ID, engine.TaskClaimed)
		if n := len(w.Dsh.TaskChat(id)); n != 2 {
			t.Errorf("%d messages, want the brief and one reminder", n)
		}
		contains(t, "conversation", chat(w, id), "task outcome claimed: 真写完了")
	})
}

func TestATaskThatFailed(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "下载", func(t *enginetest.Turn) {
			t.Ours("task_finish", args{"task_id": t.Task(), "summary": "网站要登录", "failed": true})
		})
		phase(t, w, k.ID, engine.TaskFailed)
		contains(t, "conversation", chat(w, id), "task outcome failed: 网站要登录")
	})
}

func TestATaskWaitsForACommandItLeftRunning(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var end func()
		k := w.StartTask(id, "编译", func(t *enginetest.Turn) { end = t.Job("make all"); t.Say("等它编完") })
		w.Sleep(10 * time.Minute)
		phase(t, w, k.ID, engine.TaskRunning)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("编好了") })
		end()
		w.Settle()
		phase(t, w, k.ID, engine.TaskClaimed)
	})
}

func TestCommandsLeftByAFinishedTaskAreEnded(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "预览", func(t *enginetest.Turn) { t.Job("serve"); t.Done("好了") })
		w.Sleep(time.Minute)
		if stops, _ := w.Dsh.Counts(); stops != 1 {
			t.Errorf("stopped %d times, want once", stops)
		}
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopLeaves = []string{"serve"} })
		w.StartTask(id, "再预览", func(t *enginetest.Turn) { t.Job("serve"); t.Done("好了") })
		w.Sleep(time.Minute)
		contains(t, "conversation", chat(w, id), "notice not_stopped (left serve)")
	})
}

// Approvals must not cross over to another whale or another task.
func TestRequestsOfTasksDoNotCrossOver(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a, b := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		done := map[string]bool{}
		ask := func(name string) enginetest.Scene {
			return func(t *enginetest.Turn) {
				done[name] = t.Do("bash", `{"command":"rm `+name+`"}`, "删"+name)
				t.Done("好了")
			}
		}
		one := w.StartTask(a, "一", ask("one"))
		two := w.StartTask(a, "二", ask("two"))
		three := w.StartTask(b, "三", ask("three"))
		w.Dsh.Play(a, func(t *enginetest.Turn) { done["chat"] = t.Do("bash", `{"command":"rm chat"}`, "删chat") })
		w.Say(a, "删")
		all, err := w.Waiting(ctx)
		w.Must(err)
		of := map[int64]int64{}
		for _, x := range all {
			of[x.TaskID] = x.ID
			if x.TaskID != 0 && x.MessageID == 0 || x.WhaleID == b != (x.TaskID == three.ID) {
				t.Errorf("the request %+v", x)
			}
		}
		if len(of) != 4 {
			t.Fatalf("waiting: %+v", all)
		}
		k := phase(t, w, two.ID, engine.TaskAwaitingApproval)
		if k.WhaleID != a {
			t.Errorf("task %+v", k)
		}
		w.Must(w.Approve(ctx, of[two.ID]))
		if !done["two"] || len(done) != 1 {
			t.Errorf("done after approving the second: %v", done)
		}
		phase(t, w, two.ID, engine.TaskClaimed)
		phase(t, w, one.ID, engine.TaskAwaitingApproval)
		phase(t, w, three.ID, engine.TaskAwaitingApproval)
		w.Must(w.Deny(ctx, of[three.ID]))
		if done["three"] || len(done) != 2 {
			t.Errorf("done after refusing the third: %v", done)
		}
		if _, there := done["chat"]; there {
			t.Error("the chat went on without a decision")
		}
		// Stopping the chat leaves the task alone, and its request.
		w.Must(w.Stop(ctx, a))
		if x := w.Waits(); x.ID != of[one.ID] {
			t.Errorf("waiting: %+v", x)
		}
	})
}

func TestAQuestionOfATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "选", func(t *enginetest.Turn) {
			got := t.Question(engine.Question{ID: "q", Text: "哪个", Choices: []engine.Choice{{Label: "甲"}}})
			t.Done("选了" + got[0].Choices[0])
		})
		phase(t, w, k.ID, engine.TaskAwaitingAnswer)
		state(t, w, id, engine.Waiting)
		w.Must(w.Answer(ctx, w.Waits().ID, "甲"))
		if k := phase(t, w, k.ID, engine.TaskClaimed); k.Summary != "选了甲" {
			t.Errorf("summary %q", k.Summary)
		}
	})
}

func TestTheOriginOfATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		m, err := w.AddMemory(ctx, engine.NewMemory{WhaleID: id, Kind: "agreement", Content: "周五发周报"})
		w.Must(err)
		theirs, err := w.AddMemory(ctx, engine.NewMemory{WhaleID: other, Kind: "fact", Content: "别人的"})
		w.Must(err)
		w.Dsh.PlayTask(id, long)
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			if _, refused := turn.Ours("task_start", args{"title": "周报", "brief": "写", "memory_id": theirs.ID}); !refused {
				t.Error("a task for a memory of another whale")
			}
			turn.Ours("task_start", args{"title": "周报", "brief": "写", "memory_id": m.ID})
		})
		said := w.Say(id, "该写周报了")
		all, err := w.Tasks(ctx, id)
		w.Must(err)
		if len(all) != 1 || all[0].Origin != (engine.Origin{MessageID: said.ID, MemoryID: m.ID}) {
			t.Errorf("tasks: %+v", all)
		}
	})
}

func TestATaskCannotStartTasksOrPassForTheChat(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.StartTask(id, "一", func(turn *enginetest.Turn) {
			// It leaves out its number, which must not make it the chat.
			if answer, refused := turn.Ours("task_start", args{"title": "二", "brief": "x"}); !refused {
				t.Errorf("a task started a task: %s", answer)
			}
			if answer, refused := turn.Ours("memory_write", args{"kind": "fact", "content": "记自后台任务"}); !refused {
				t.Errorf("a task saved a memory: %s", answer)
			}
			turn.Done("好了")
		})
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			if answer, refused := turn.Ours("task_finish", args{"task_id": 1, "summary": "x"}); !refused {
				t.Errorf("the chat closed a task: %s", answer)
			}
		})
		w.Say(id, "收了吧")
		changes, _, err := memory.NewStore(w.DB, time.Now, memory.Config{}).ChangesSince(ctx, id, 0)
		w.Must(err)
		if len(changes) != 0 {
			t.Errorf("changes: %+v", changes)
		}
	})
}

func TestATaskWorksOnlyWhereTheWhaleMay(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine, not := real(t), t.TempDir()
		w.Must(w.UpdateWhale(ctx, id, engine.WhaleUpdate{Folders: &[]string{mine}}))
		w.Sleep(5 * time.Second)
		w.Dsh.PlayTask(id, long)
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			answer, refused := turn.Ours("task_start", args{"title": "一", "brief": "x", "folder": not})
			if !refused || !strings.Contains(answer, "folder_request") {
				t.Errorf("working in a folder it may not touch: %s", answer)
			}
			if answer, refused := turn.Ours("task_start", args{"title": "二", "brief": "x", "folder": mine}); refused {
				t.Error(answer)
			}
		})
		w.Say(id, "干活")
		all, err := w.Tasks(ctx, id)
		w.Must(err)
		if len(all) != 1 || all[0].Title != "二" || all[0].WorkDir != mine {
			t.Errorf("tasks: %+v", all)
		}
		// dsh lets a session write where it runs, and nowhere else.
		if dir := w.Dsh.Dir(w.Dsh.TaskChat(id)[0].Session); dir != mine {
			t.Errorf("it runs in %s", dir)
		}
		contains(t, "the brief", w.Dsh.TaskChat(id)[0].Text, mine, "nowhere else")
	})
}

// It must never happen that work goes on over its limit.
func TestATaskStopsAtItsLimit(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 10_000, Task: 100, Run: 100}))
		steps := 0
		k := w.StartTask(id, "查资料", func(t *enginetest.Turn) {
			for {
				t.Spend(40, 10, 100, window)
				steps++
				t.Pause(time.Second)
			}
		})
		w.Sleep(time.Minute)
		if steps != 2 {
			t.Errorf("%d rounds of 50 with a limit of 100, want 2", steps)
		}
		k = phase(t, w, k.ID, engine.TaskInterrupted)
		if k.Tokens != 100 {
			t.Errorf("used %d", k.Tokens)
		}
		contains(t, "conversation", chat(w, id), "task outcome interrupted: over_limit: task 100 of", "work  100")

		if err := w.ContinueTask(ctx, k.ID, 0); err == nil {
			t.Error("it goes on with nothing left to spend")
		}
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Spend(30, 0, 100, window); t.Done("够了") })
		w.Must(w.ContinueTask(ctx, k.ID, 200))
		phase(t, w, k.ID, engine.TaskClaimed)
	})
}

func TestATaskStopsAtTheLimitOfTheDay(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 100, Task: 1000, Run: 100}))
		k := w.StartTask(id, "查资料", func(t *enginetest.Turn) { t.Spend(120, 0, 100, window); t.Pause(time.Second); t.Done("x") })
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskInterrupted)
		contains(t, "conversation", chat(w, id), "over_limit: day", "task 查资料 120")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			if _, refused := turn.Ours("task_start", args{"title": "再来", "brief": "x"}); !refused {
				t.Error("a task was started with nothing left for the day")
			}
		})
		w.Say(id, "再来一件")
		w.Sleep(24 * time.Hour)
		w.Must(w.ContinueTask(ctx, k.ID, 0))
		phase(t, w, k.ID, engine.TaskClaimed)
	})
}

func TestAFileFromBeforeAnInterruptionCounts(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var path string
		k := w.StartTask(id, "写", func(t *enginetest.Turn) {
			path = write(t, "a.txt", "x")
			now := time.Now() // the disk does not go by the clock of the test
			os.Chtimes(path, now, now)
			t.Hang()
		})
		w.Sleep(time.Hour)
		w.Restart()
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了", evidence{"kind": "file", "path": path}) })
		w.Must(w.ContinueTask(ctx, k.ID, 0))
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskVerified)
	})
}

func TestATaskCannotGiveItselfAHigherLimit(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			if _, refused := turn.Ours("task_start", args{"title": "一", "brief": "x", "token_limit": 6_000_000}); !refused {
				t.Error("a limit above the one of the user")
			}
		})
		w.Say(id, "干活")
	})
}

func TestAnErrorInterruptsATaskAndItCanGoOn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "查", func(t *enginetest.Turn) { t.Say("一半"); t.Fail(engine.Offline, "no route") })
		phase(t, w, k.ID, engine.TaskInterrupted)
		contains(t, "conversation", chat(w, id), "task outcome interrupted: failed: offline")
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了", evidence{"kind": "file", "path": write(t, "b", "x")}) })
		w.Must(w.ContinueTask(ctx, k.ID, 0))
		phase(t, w, k.ID, engine.TaskVerified)
		p := w.Dsh.TaskChat(id)
		if len(p) != 2 || p[0].Session != p[1].Session {
			t.Errorf("it went on with %+v", p)
		}
		if err := w.ContinueTask(ctx, k.ID, 0); err == nil {
			t.Error("a finished task goes on")
		}
	})
}

func TestATaskThatLostItsContextIsToldItsBriefAgain(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "长文", func(t *enginetest.Turn) {
			t.Compact()
			if p := t.Steered(); !strings.Contains(p.Text, "把长文这件事做完") {
				panic("told " + p.Text)
			}
			t.Say("接着写")
			t.Fail(engine.Offline, "")
		})
		w.Forget(w.Dsh.TaskChat(id)[0].Session)
		w.Restart()
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Done("好了") })
		w.Must(w.ContinueTask(ctx, k.ID, 0))
		p := w.Dsh.TaskChat(id)
		w.Logged() // that the session is lost
		contains(t, "a new session", p[len(p)-1].Text, "把长文这件事做完", "接着写")
		phase(t, w, k.ID, engine.TaskClaimed)
	})
}

// It must never happen that a dead task shows as running after a restart.
func TestARestartInterruptsTasks(t *testing.T) {
	for name, again := range map[string]func(*enginetest.World){"quit": (*enginetest.World).Restart, "power cut": (*enginetest.World).Kill} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				k := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Say("一半"); t.Do("bash", rm, "清一下") })
				phase(t, w, k.ID, engine.TaskAwaitingApproval)
				asked := w.Waits().ID
				again(w)
				w.Settle()
				if n := strings.Count(chat(w, id), "task outcome interrupted"); n != 1 {
					t.Errorf("told %d times:\n%s", n, chat(w, id))
				}
				lacks(t, "the chat was not cut off", chat(w, id), "notice")
				k = phase(t, w, k.ID, engine.TaskInterrupted)
				if !k.Resumes {
					t.Error("its session is there, so it can go on where it was")
				}
				if n := len(w.Dsh.Prompts()); n != 0 {
					t.Errorf("%d messages were sent without being asked", n)
				}
				state(t, w, id, engine.Done) // there is something new to see
				// Approving what lapsed gets it going again.
				w.Dsh.PlayTask(id, func(t *enginetest.Turn) {
					if !t.Do("bash", rm, "清一下") {
						panic("refused")
					}
					t.Done("好了")
				})
				w.Must(w.Approve(ctx, asked))
				approvedAgain(t, w, asked)
				phase(t, w, k.ID, engine.TaskClaimed)
			})
		})
	}
}

func TestAPowerCutBeforeTheCardIsMadeUpFor(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		m := w.Say(id, "干活")
		_, err := task.NewStore(w.DB, time.Now).Create(ctx, task.New{WhaleID: id, Title: "刚开头", Brief: "x", Origin: task.Origin{MessageID: m.ID}})
		w.Must(err)
		w.Kill()
		contains(t, "conversation", chat(w, id), "task interrupted: 刚开头", "task outcome interrupted")
	})
}

func TestACrashOfDshInterruptsTasks(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "整理", func(t *enginetest.Turn) { t.Job("make"); t.Hang() })
		w.Dsh.Crash()
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskInterrupted)
		contains(t, "conversation", chat(w, id), "cut_off (left make)")
		w.Say(id, "在吗")
		contains(t, "conversation", chat(w, id), "whale done: ok")
	})
}

func TestStoppingATask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "搬文件", func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"mv a b"}`, "")
			t.Job("rsync")
			t.Hang()
		})
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopLags = time.Second })
		w.Must(w.StopTask(ctx, k.ID))
		if k := phase(t, w, k.ID, engine.TaskRunning); !k.Stopping {
			t.Error("it does not show that it is being stopped")
		}
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskStopped)
		contains(t, "conversation", chat(w, id), "task outcome stopped: stopped (did bash: mv a b)")
		w.Must(w.StopTask(ctx, k.ID)) // twice does nothing
		if n := strings.Count(chat(w, id), "outcome"); n != 1 {
			t.Errorf("%d outcomes", n)
		}
	})
}

// dsh sets the model going again when a command ends, also long after the task
// that began it.
func TestACommandThatOutlivesItsTaskDoesNotSetItGoingAgain(t *testing.T) {
	for name, stop := range map[string]bool{"stopped": true, "finished": false} {
		t.Run(name, func(t *testing.T) {
			enginetest.Run(t, func(w *enginetest.World) {
				id := w.NewWhale("小蓝", "")
				w.Dsh.Do(func(f *enginetest.Faults) { f.StopLeaves = []string{"serve"} })
				var end func()
				k := w.StartTask(id, "预览", func(t *enginetest.Turn) {
					end = t.Job("serve")
					if stop {
						t.Hang()
					}
					t.Done("好了")
				})
				if stop {
					w.Must(w.StopTask(ctx, k.ID))
				}
				w.Sleep(time.Minute)
				w.Dsh.Do(func(f *enginetest.Faults) { f.StopLeaves, f.TurnLags = nil, time.Second })
				went := false
				w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Pause(time.Second); t.Use("bash", `{"command":"rm x"}`, ""); went = true })
				end()
				w.Settle()
				if stop {
					phase(t, w, k.ID, engine.TaskRunning) // not before that is over
				}
				w.Sleep(time.Minute)
				if went {
					t.Error("it went on")
				}
				if stop {
					phase(t, w, k.ID, engine.TaskStopped)
				}
			})
		})
	}
}

// It must never happen that something runs on and shows as stopped.
func TestATaskThatDoesNotStopIsNotCalledStopped(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		var end func()
		k := w.StartTask(id, "搬文件", func(t *enginetest.Turn) { end = t.Job("rsync"); t.Hang() })
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopLeaves = []string{"rsync"} })
		w.Must(w.StopTask(ctx, k.ID))
		w.Sleep(time.Minute)
		k = phase(t, w, k.ID, engine.TaskRunning)
		if len(k.Left) != 1 || k.Left[0] != "rsync" {
			t.Errorf("left: %v", k.Left)
		}
		contains(t, "conversation", chat(w, id), "not_stopped (left rsync)")
		lacks(t, "conversation", chat(w, id), "notice stopped")
		end()
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskStopped)
	})
}

func TestStoppingATaskThatCannotBeReached(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "搬文件", long)
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopHangs = true })
		w.Must(w.StopTask(ctx, k.ID))
		w.Sleep(time.Minute)
		phase(t, w, k.ID, engine.TaskRunning)
		contains(t, "conversation", chat(w, id), "notice not_stopped")
		w.Dsh.Do(func(f *enginetest.Faults) { f.StopHangs = false })
		w.Must(w.StopTask(ctx, k.ID))
		phase(t, w, k.ID, engine.TaskStopped)
	})
}

func TestGivingUpAnInterruptedTask(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		k := w.StartTask(id, "查", long)
		w.Restart()
		w.Must(w.StopTask(ctx, k.ID))
		phase(t, w, k.ID, engine.TaskStopped)
	})
}

func TestATaskDoesNotKeepTheOthersFromTalking(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		a := w.NewWhale("小蓝", "")
		k := w.StartTask(a, "一小时", func(t *enginetest.Turn) { t.Pause(time.Hour); t.Done("好了") })
		made := apart(w, "阿白")
		w.Say(made, "你好")
		contains(t, "the new whale has to wait", chat(w, made), "user sending: 你好")
		waits(t, w, made, engine.Wait{For: engine.WaitOthers, Whales: []int64{a}})
		w.Say(a, "在吗")
		contains(t, "the old one does not", chat(w, a), "user sent: 在吗\nwhale done: ok")
		w.Sleep(2 * time.Hour)
		phase(t, w, k.ID, engine.TaskClaimed)
		contains(t, "the new whale", chat(w, made), "whale done: ok")
	})
}

func TestDeletingAWhaleEndsItsTasks(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		w.NewWhale("小蓝", "")
		id := w.NewWhale("阿白", "")
		k := w.StartTask(id, "干活", func(t *enginetest.Turn) { t.Job("make"); t.Do("bash", rm, "") })
		w.Must(w.DeleteWhale(ctx, id))
		if _, err := w.Task(ctx, k.ID); err == nil {
			t.Error("the task is still there")
		}
		if all, _ := w.Waiting(ctx); len(all) != 0 {
			t.Errorf("still waiting: %+v", all)
		}
		w.Sleep(time.Hour)
	})
}

func TestDeletingAWhaleGivesNothingBackToSpend(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		first := w.NewWhale("小蓝", "")
		id := w.NewWhale("阿白", "")
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 100, Task: 1000, Run: 100}))
		w.StartTask(id, "干活", func(t *enginetest.Turn) { t.Spend(120, 0, 100, window); t.Done("x") })
		w.Sleep(time.Minute)
		w.Must(w.DeleteWhale(ctx, id))
		today, err := w.SpentToday(ctx)
		w.Must(err)
		if want := []engine.SpentOn{{What: engine.SpentGone, Tokens: 120}}; today.Used != 120 || !slices.Equal(today.On, want) {
			t.Errorf("spent today: %+v, want 120 on %+v", today, want)
		}
		w.Dsh.Play(first, func(turn *enginetest.Turn) {
			if _, refused := turn.Ours("task_start", args{"title": "再来", "brief": "x"}); !refused {
				t.Error("a task was started with nothing left for the day")
			}
		})
		w.Say(first, "再来一件")
	})
}

func TestATaskThatCannotBegin(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "一")
		w.Dsh.Do(func(f *enginetest.Faults) { f.NewSession = []error{os.ErrPermission} })
		k := w.StartTask(id, "查")
		phase(t, w, k.ID, engine.TaskInterrupted)
		w.Logged()
	})
}

func TestAMessageToATaskThatWentWrongIsNotLeftRunning(t *testing.T) {
	start := func(w *enginetest.World, lag func(f *enginetest.Faults)) {
		id := w.NewWhale("小蓝", "")
		w.Say(id, "一")
		w.Dsh.PlayTask(id, long)
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("task_start", args{"title": "查", "brief": "x"})
		})
		w.Dsh.Do(func(f *enginetest.Faults) { f.SendLost = []error{nil, os.ErrDeadlineExceeded}; lag(f) })
		w.Say(id, "查")
		w.Sleep(time.Minute)
	}
	t.Run("the error comes before the turn", func(t *testing.T) {
		enginetest.Run(t, func(w *enginetest.World) {
			start(w, func(f *enginetest.Faults) { f.TurnLags = time.Second })
			k := phase(t, w, 1, engine.TaskInterrupted)
			if stops, _ := w.Dsh.Counts(); stops != 1 {
				t.Errorf("dsh may have taken it, and was stopped %d times: %+v", stops, k)
			}
			w.Logged()
		})
	})
	// The whale has read it by then, so it did get through.
	t.Run("the error comes after the turn has begun", func(t *testing.T) {
		enginetest.Run(t, func(w *enginetest.World) {
			start(w, func(f *enginetest.Faults) { f.LostLags = time.Second })
			phase(t, w, 1, engine.TaskRunning)
			if stops, _ := w.Dsh.Counts(); stops != 0 {
				t.Errorf("stopped %d times", stops)
			}
		})
	})
}

func TestTheWhaleIsToldWhatIsOpen(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id, other := w.NewWhale("小蓝", ""), w.NewWhale("阿白", "")
		w.StartTask(id, "整理发票", long)
		w.Dsh.PlayTask(id, func(t *enginetest.Turn) { t.Do("bash", rm, "清一下") })
		w.Dsh.Play(id, func(t *enginetest.Turn) {
			t.Ours("task_start", args{"title": "清理", "brief": "x"})
			t.Ours("folder_request", args{"path": "/private/etc", "reason": "发票在那里"})
			asks(other, "上月花了多少")(t)
			t.Spend(1, 1, 300_000, window) // enough to have it compacted
		})
		w.Dsh.Play(other, long)
		w.Say(id, "一起来")
		w.Sleep(time.Minute)
		w.Say(id, "到哪了")
		p := w.Dsh.Chat(id)
		contains(t, "after a compaction", p[len(p)-1].Text, "整理发票", "清一下", "发票在那里", "上月花了多少", "阿白")
	})
}

// The interface lists tasks without reading the chat, so how one was left has
// to be in it, and an event has to come once it is.
func TestATaskSaysHowItWasLeft(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		last := func(id int64) (k engine.Task) {
			for _, e := range w.Events() {
				if e.Kind == engine.TaskChanged && e.TaskID == id {
					k = *e.Task
				}
			}
			return k
		}
		stopped := w.StartTask(id, "整理", func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"ls"}`, "a")
			t.Hang()
		})
		if stopped.Why != nil {
			t.Errorf("at work, and left because of %+v", stopped.Why)
		}
		w.Must(w.StopTask(ctx, stopped.ID))
		if k := last(stopped.ID); k.Phase != engine.TaskStopped || k.Why == nil || k.Why.Kind != engine.NoticeStopped || len(k.Why.Did) != 1 {
			t.Errorf("told of %+v, why %+v", k, k.Why)
		}
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1_000_000, Task: 10, Run: 10}))
		over := w.StartTask(id, "大活", func(t *enginetest.Turn) { t.Spend(20, 0, 1, window); t.Pause(time.Hour) })
		if k := last(over.ID); k.Phase != engine.TaskInterrupted || k.Why == nil || k.Why.Over == nil || k.Why.Over.Used != 20 {
			t.Errorf("told of %+v, why %+v", k, k.Why)
		}
		w.Must(w.SetLimits(ctx, engine.Limits{Day: 1_000_000, Task: 1_000_000, Run: 10}))
		quit := w.StartTask(id, "长的", func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"ls"}`, "a")
			t.Hang()
		})
		w.Restart()
		if k := w.TaskNow(quit.ID); k.Why == nil || k.Why.Kind != engine.NoticeQuit || len(k.Why.Did) != 1 {
			t.Errorf("after quitting, why %+v", k.Why)
		}
		w.Must(w.ContinueTask(ctx, quit.ID, 0))
		if k := w.TaskNow(quit.ID); k.Why != nil {
			t.Errorf("done, and left because of %+v", k.Why)
		}
		crash := w.StartTask(id, "又一件", func(t *enginetest.Turn) {
			t.Use("bash", `{"command":"ls"}`, "a")
			t.Hang()
		})
		w.Kill()
		if k := w.TaskNow(crash.ID); k.Why == nil || k.Why.Kind != engine.NoticeCutOff || len(k.Why.Did) != 1 {
			t.Errorf("after the power went, why %+v", k.Why)
		}
	})
}

// Later on, task_list is how a whale finds what a task made and where, after
// the chat that started it has been compacted away.
func TestTheListSaysWhereATaskWorkedAndWhatItHandedIn(t *testing.T) {
	enginetest.Run(t, func(w *enginetest.World) {
		id := w.NewWhale("小蓝", "")
		mine := attached(w, id)
		var table, notes string
		startIn(w, id, "整理发票", mine, func(turn *enginetest.Turn) {
			table, notes = putIn(t, mine, "发票.csv", "a,b"), putIn(t, mine, "说明.md", "x")
			turn.Ours("present", args{"paths": []string{table}, "note": "表"})
			turn.Done("整理好了", evidence{"kind": "file", "path": notes})
		})
		own := w.StartTask(id, "查资料", func(turn *enginetest.Turn) { turn.Done("查到了") })
		var list string
		w.Dsh.Play(id, func(turn *enginetest.Turn) {
			list, _ = turn.Ours("task_list", args{})
			turn.Say("好")
		})
		w.Say(id, "上次那份表在哪")
		contains(t, "the list", list, "worked in "+mine, "handed in "+table+", "+notes, "worked in "+w.TaskNow(own.ID).WorkDir)
	})
}
